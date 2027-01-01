#!/usr/bin/env python3
"""Behavioral tests for the deterministic CI NLP stub.

The stub stands in for the protected production NLP compute perimeter in the
promise pipeline. It must reproduce the SEC-ACCESS-1 contract closely enough
that a worker missing X-Internal-Auth cannot turn CI green.
"""

from __future__ import annotations

import json
import os
import socket
import subprocess
import sys
import time
import unittest
import urllib.error
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
STUB = ROOT / "scripts" / "testing" / "nlp_embed_stub.py"
TOKEN = "stub-test-internal-token"


def free_port() -> int:
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return int(sock.getsockname()[1])


def post_json(url: str, payload: dict, token: str | None = None) -> tuple[int, dict]:
    headers = {"Content-Type": "application/json"}
    if token is not None:
        headers["X-Internal-Auth"] = token
    req = urllib.request.Request(
        url,
        data=json.dumps(payload).encode("utf-8"),
        method="POST",
        headers=headers,
    )
    try:
        with urllib.request.urlopen(req, timeout=5) as response:
            return response.status, json.loads(response.read().decode("utf-8"))
    except urllib.error.HTTPError as exc:
        return exc.code, json.loads(exc.read().decode("utf-8"))


class StubProcess:
    def __init__(self, *args: str, env_token: str | None = None):
        self.args = args
        self.env_token = env_token
        self.proc: subprocess.Popen[str] | None = None
        self.port = free_port()
        self._output: str | None = None

    def __enter__(self) -> "StubProcess":
        env = os.environ.copy()
        env.pop("NLP_INTERNAL_TOKEN", None)
        if self.env_token is not None:
            env["NLP_INTERNAL_TOKEN"] = self.env_token
        self.proc = subprocess.Popen(
            [sys.executable, str(STUB), "--port", str(self.port), *self.args],
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            text=True,
            env=env,
        )
        return self

    def wait_ready(self) -> None:
        assert self.proc is not None
        url = f"http://127.0.0.1:{self.port}/health"
        for _ in range(50):
            if self.proc.poll() is not None:
                raise AssertionError(f"stub exited early: {self.output()}")
            try:
                with urllib.request.urlopen(url, timeout=1) as response:
                    if response.status == 200:
                        return
            except OSError:
                time.sleep(0.05)
        raise AssertionError(f"stub did not become ready: {self.output()}")

    def url(self, path: str) -> str:
        return f"http://127.0.0.1:{self.port}{path}"

    def output(self) -> str:
        if self.proc is None:
            return ""
        if self._output is not None:
            return self._output
        if self.proc.poll() is None:
            self.proc.kill()
        try:
            out, _ = self.proc.communicate(timeout=5)
        except subprocess.TimeoutExpired:
            self.proc.kill()
            out, _ = self.proc.communicate(timeout=5)
        self._output = out or ""
        return self._output

    def __exit__(self, exc_type, exc, tb) -> None:
        if self.proc is not None:
            self.output()


class TestNlpEmbedStubAuth(unittest.TestCase):
    def test_missing_token_is_fail_closed_at_startup(self):
        with StubProcess() as stub:
            assert stub.proc is not None
            rc = stub.proc.wait(timeout=15)
            self.assertEqual(rc, 2)
            self.assertIn("internal-token", stub.output())

    def test_protected_endpoints_require_internal_token(self):
        with StubProcess(env_token=TOKEN) as stub:
            stub.wait_ready()
            payload = {"text": "knowledge graph contract", "title": "contract", "top_n": 3}

            for path in ("/embed", "/extract_keywords"):
                status, _ = post_json(stub.url(path), payload)
                self.assertEqual(status, 401, path)
                status, _ = post_json(stub.url(path), payload, token="wrong")
                self.assertEqual(status, 401, path)
                status, _ = post_json(stub.url(path), payload, token="tokén")
                self.assertEqual(status, 401, path)

            status, body = post_json(stub.url("/embed"), payload, token=TOKEN)
            self.assertEqual(status, 200)
            self.assertEqual(len(body["embedding"]), 384)

            status, body = post_json(stub.url("/extract_keywords"), payload, token=TOKEN)
            self.assertEqual(status, 200)
            self.assertIn("keywords", body)

    def test_health_remains_open(self):
        with StubProcess(env_token=TOKEN) as stub:
            stub.wait_ready()
            with urllib.request.urlopen(stub.url("/health"), timeout=3) as response:
                self.assertEqual(response.status, 200)


if __name__ == "__main__":
    unittest.main()
