"""Regression coverage for the archival W-1 synthetic-data client.

The utility calls the Personal NLP `/embed` endpoint directly. Since SEC-ACCESS-1
that endpoint is fail-closed, so the utility must send the same internal token
instead of becoming an unauthenticated client.
"""

import importlib.util
import json
from pathlib import Path

import pytest


def load_module():
    repo = Path(__file__).parents[2]
    path = repo / "work-w1" / "make_synthetic.py"
    spec = importlib.util.spec_from_file_location("make_synthetic", path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def test_embed_sends_internal_auth_header(monkeypatch):
    module = load_module()
    monkeypatch.setenv("NLP_INTERNAL_TOKEN", "owner-test-token")
    captured = {}

    class Response:
        def __enter__(self):
            return self

        def __exit__(self, *args):
            return False

        def read(self):
            return json.dumps({"embedding": [0.1, 0.2]}).encode()

    def fake_urlopen(request, timeout):
        captured["request"] = request
        captured["timeout"] = timeout
        return Response()

    monkeypatch.setattr(module.urllib.request, "urlopen", fake_urlopen)

    assert module.embed("hello") == [0.1, 0.2]
    request = captured["request"]
    headers = dict(request.header_items())
    assert headers["X-internal-auth"] == "owner-test-token"
    assert headers["Content-type"] == "application/json"


def test_embed_requires_configured_internal_token(monkeypatch):
    module = load_module()
    monkeypatch.delenv("NLP_INTERNAL_TOKEN", raising=False)

    def forbidden_urlopen(*args, **kwargs):
        raise AssertionError("request must not be sent without NLP_INTERNAL_TOKEN")

    monkeypatch.setattr(module.urllib.request, "urlopen", forbidden_urlopen)
    with pytest.raises(RuntimeError, match="NLP_INTERNAL_TOKEN"):
        module.embed("hello")
