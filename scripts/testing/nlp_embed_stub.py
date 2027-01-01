#!/usr/bin/env python3
"""Small deterministic NLP HTTP stub for CI promise tests.

The production NLP service loads a transformer model, which is far too heavy for
the PR smoke job. PROMISES-1 is testing the asynchronous pipeline contract —
note creation → embedding task → gamma link → graph payload — not model quality.
This stub implements the two endpoints the worker needs and produces a
bag-of-words hashing embedding: texts sharing most tokens are close, unrelated
texts are not.
"""

from __future__ import annotations

import argparse
import hashlib
import hmac
import json
import math
import os
import re
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from typing import Any

DIMENSIONS = 384
TOKEN_RE = re.compile(r"[\w-]+", re.UNICODE)


def embedding_for(text: str) -> list[float]:
    vec = [0.0] * DIMENSIONS
    for token in TOKEN_RE.findall(text.lower()):
        digest = hashlib.sha256(token.encode("utf-8")).digest()
        value = int.from_bytes(digest[:8], "big")
        index = value % DIMENSIONS
        sign = 1.0 if value & (1 << 63) else -1.0
        vec[index] += sign

    norm = math.sqrt(sum(x * x for x in vec))
    if norm == 0.0:
        return vec
    return [x / norm for x in vec]


def keywords_for(text: str, top_n: int) -> list[dict[str, Any]]:
    counts: dict[str, int] = {}
    surfaces: dict[str, str] = {}
    for surface in TOKEN_RE.findall(text):
        token = surface.lower()
        counts[token] = counts.get(token, 0) + 1
        surfaces.setdefault(token, surface)

    ordered = sorted(counts, key=lambda token: (-counts[token], token))[:top_n]
    total = max(1, sum(counts.values()))
    return [
        {"keyword": token, "surface": surfaces[token], "weight": counts[token] / total}
        for token in ordered
    ]


class Handler(BaseHTTPRequestHandler):
    internal_token = ""

    def log_message(self, fmt: str, *args: Any) -> None:  # keep CI logs readable
        return

    def internal_auth_ok(self) -> bool:
        if not self.internal_token:
            return False
        token = self.headers.get("X-Internal-Auth", "")
        return hmac.compare_digest(token.encode("utf-8"), self.internal_token.encode("utf-8"))

    def send_json(self, payload: dict[str, Any], status: int = 200) -> None:
        body = json.dumps(payload).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def read_json(self) -> dict[str, Any]:
        length = int(self.headers.get("Content-Length", "0"))
        try:
            return json.loads(self.rfile.read(length) or b"{}")
        except json.JSONDecodeError:
            return {}

    def do_GET(self) -> None:  # noqa: N802 - stdlib handler API
        if self.path == "/health":
            self.send_json({"status": "healthy", "model": "ci-hash-embedding-stub"})
            return
        self.send_json({"error": "not found"}, 404)

    def do_POST(self) -> None:  # noqa: N802 - stdlib handler API
        if self.path in ("/embed", "/extract_keywords") and not self.internal_auth_ok():
            self.send_json({"detail": "Invalid or missing internal authentication token"}, 401)
            return

        payload = self.read_json()
        title = str(payload.get("title") or "")
        text = str(payload.get("text") or "")
        combined = f"{title} {text}".strip()

        if self.path == "/embed":
            self.send_json({"embedding": embedding_for(combined)})
            return

        if self.path == "/extract_keywords":
            top_n = int(payload.get("top_n") or 10)
            self.send_json(
                {
                    "extractor": "ci-hash-keyword-stub",
                    "keywords": keywords_for(combined, max(0, top_n)),
                }
            )
            return

        self.send_json({"error": "not found"}, 404)


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--host", default="127.0.0.1")
    parser.add_argument("--port", type=int, default=15002)
    parser.add_argument("--internal-token", default=os.environ.get("NLP_INTERNAL_TOKEN", ""))
    args = parser.parse_args()

    if not args.internal_token.strip():
        parser.error("--internal-token or NLP_INTERNAL_TOKEN is required")

    Handler.internal_token = args.internal_token
    server = ThreadingHTTPServer((args.host, args.port), Handler)
    print(f"NLP stub listening on http://{args.host}:{args.port}", flush=True)
    server.serve_forever()


if __name__ == "__main__":
    main()
