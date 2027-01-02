import pytest
import sys
import os
import re
import asyncio
import time
import numpy as np
import httpx
from pathlib import Path
from fastapi.testclient import TestClient
from unittest.mock import patch, MagicMock

# Add the parent directory to the path to import app modules
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from app.main import app
from app.models import ExtractKeywordsRequest, EmbedRequest

TEST_AUTH_HEADERS = {"X-Internal-Auth": "pytest-internal-token"}

# Create test client
client = TestClient(app, headers=TEST_AUTH_HEADERS)


class TestHealthEndpoint:
    @patch("app.main.is_model_loaded", return_value=True)
    @patch("app.main.ensure_model_loaded", return_value=True)
    def test_health_endpoint(self, _mock_loaded, _mock_is_loaded):
        """Test the health check endpoint"""
        response = client.get("/health")
        assert response.status_code == 200
        data = response.json()
        assert data["status"] == "healthy"
        assert data["model_loaded"] is True
        assert "version" in data

    def test_health_stays_responsive_while_keywords_are_computed(self):
        """CPU-bound endpoints run off the event loop, so probes are not starved."""

        async def scenario():
            transport = httpx.ASGITransport(app=app)
            async with httpx.AsyncClient(
                transport=transport, base_url="http://testserver"
            ) as async_client:
                def slow_extract(*_args):
                    time.sleep(0.35)
                    return []

                with (
                    patch("app.main.extract_keywords", side_effect=slow_extract),
                    patch("app.main.is_model_loaded", return_value=True),
                ):
                    started = time.perf_counter()
                    extract_task = asyncio.create_task(
                        async_client.post("/extract_keywords", json={"text": "x"}, headers=TEST_AUTH_HEADERS)
                    )
                    health_response = await asyncio.create_task(
                        async_client.get("/health")
                    )
                    health_elapsed = time.perf_counter() - started

                    assert health_response.status_code == 200
                    assert health_elapsed < 0.25
                    extract_response = await extract_task
                    assert extract_response.status_code == 200

        asyncio.run(scenario())


class TestInternalAuth:
    protected_cases = [
        ("/extract_keywords", {"text": "hello"}, "app.main.extract_keywords"),
        ("/embed", {"text": "hello"}, "app.main.get_embedding_model"),
        ("/normalize", {"text": "hello"}, "app.main.get_embedding_model"),
        ("/similarity", {"text_a": "a", "text_b": "b"}, "app.main.compute_similarity"),
    ]

    @pytest.mark.parametrize("path,payload,patch_target", protected_cases)
    def test_missing_or_wrong_token_is_401_before_nlp_work(self, path, payload, patch_target):
        unauthenticated = TestClient(app)
        for headers in ({}, {"X-Internal-Auth": "wrong-token"}):
            with patch(patch_target) as mocked_work:
                response = unauthenticated.post(path, json=payload, headers=headers)
            assert response.status_code == 401
            mocked_work.assert_not_called()

    @patch("app.main.is_model_loaded", return_value=True)
    def test_health_remains_open_without_token(self, _mock_loaded):
        response = TestClient(app).get("/health")
        assert response.status_code == 200

    @pytest.mark.parametrize("token_value", [None, "", "   "])
    def test_lifespan_fails_closed_without_internal_token(self, monkeypatch, token_value):
        from app.main import lifespan

        if token_value is None:
            monkeypatch.delenv("NLP_INTERNAL_TOKEN", raising=False)
        else:
            monkeypatch.setenv("NLP_INTERNAL_TOKEN", token_value)

        async def enter_lifespan():
            async with lifespan(app):
                pass

        with patch("app.main.ensure_model_loaded") as mock_ensure:
            with pytest.raises(RuntimeError, match="NLP_INTERNAL_TOKEN"):
                asyncio.run(enter_lifespan())
        mock_ensure.assert_not_called()

    def test_generated_openapi_marks_compute_endpoints_as_protected(self):
        client = TestClient(app)
        spec = client.get("/openapi.json").json()

        assert spec["components"]["securitySchemes"]["InternalAuth"] == {
            "type": "apiKey",
            "in": "header",
            "name": "X-Internal-Auth",
            "description": "Shared internal token required by NLP compute endpoints",
        }
        for path in ("/extract_keywords", "/embed", "/normalize", "/similarity"):
            assert spec["paths"][path]["post"]["security"] == [{"InternalAuth": []}]
        assert "security" not in spec["paths"]["/health"]["get"]

    def test_committed_openapi_yaml_marks_compute_endpoints_as_protected(self):
        text = (Path(__file__).parents[1] / "openapi.yaml").read_text(encoding="utf-8")

        assert "name: X-Internal-Auth" in text
        for path in ("/extract_keywords", "/embed", "/normalize", "/similarity"):
            match = re.search(
                rf"^  {re.escape(path)}:\n(.*?)(?=^  /|^components:)",
                text,
                re.MULTILINE | re.DOTALL,
            )
            assert match, path
            assert "- InternalAuth: []" in match.group(1), path
        health = re.search(r"^  /health:\n(.*?)(?=^  /|^components:)", text, re.MULTILINE | re.DOTALL)
        assert health and "InternalAuth" not in health.group(1)

    def test_committed_openapi_yaml_documents_real_error_codes(self):
        text = (Path(__file__).parents[1] / "openapi.yaml").read_text(encoding="utf-8")

        for path in ("/extract_keywords", "/embed", "/normalize", "/similarity"):
            match = re.search(
                rf"^  {re.escape(path)}:\n(.*?)(?=^  /|^components:)",
                text,
                re.MULTILINE | re.DOTALL,
            )
            assert match, path
            section = match.group(1)
            assert "'422'" in section, f"{path}: FastAPI validation errors are 422"
            assert "'503'" in section, f"{path}: missing internal-token configuration is 503"
            assert "'400'" not in section, f"{path}: request validation is not a 400"

    def test_missing_server_token_does_not_open_protected_endpoint(self, monkeypatch):
        monkeypatch.delenv("NLP_INTERNAL_TOKEN", raising=False)
        with patch("app.main.get_embedding_model") as mock_get_model:
            response = client.post("/embed", json={"text": "hello"})
        assert response.status_code == 503
        mock_get_model.assert_not_called()


class TestKeywordsEndpoint:
    @patch('app.main.extract_keywords')
    def test_extract_keywords_success(self, mock_extract):
        """Test successful keyword extraction"""
        # NLP-2 contract: (lemma, surface, weight) triples
        mock_extract.return_value = [("machine", "machines", 0.8), ("learning", "learning", 0.7)]

        request_data = {
            "text": "Machine learning is great",
            "top_n": 5
        }

        response = client.post("/extract_keywords", json=request_data)

        assert response.status_code == 200
        data = response.json()
        assert data["extractor"] != ""
        assert "keywords" in data
        assert len(data["keywords"]) == 2
        assert data["keywords"][0]["keyword"] == "machine"
        assert data["keywords"][0]["surface"] == "machines"
        assert data["keywords"][0]["weight"] == 0.8

        # Verify the mock was called with correct parameters
        mock_extract.assert_called_once_with("Machine learning is great", 5, "")

    @patch('app.main.extract_keywords')
    def test_extract_keywords_default_top_n(self, mock_extract):
        """Test keyword extraction with default top_n"""
        mock_extract.return_value = [("test", "test", 0.5)]
        
        request_data = {
            "text": "Test text"
        }
        
        response = client.post("/extract_keywords", json=request_data)
        
        assert response.status_code == 200
        mock_extract.assert_called_once_with("Test text", 10, "")

    @patch('app.main.extract_keywords')
    def test_extract_keywords_empty_result(self, mock_extract):
        """Test keyword extraction with empty result"""
        mock_extract.return_value = []
        
        request_data = {
            "text": "",
            "top_n": 5
        }
        
        response = client.post("/extract_keywords", json=request_data)
        
        assert response.status_code == 200
        data = response.json()
        assert data["keywords"] == []

    @patch('app.main.extract_keywords')
    def test_extract_keywords_error_handling(self, mock_extract):
        """Test error handling in keyword extraction"""
        mock_extract.side_effect = Exception("Test error")
        
        request_data = {
            "text": "Test text",
            "top_n": 5
        }
        
        response = client.post("/extract_keywords", json=request_data)
        
        assert response.status_code == 500
        assert "Test error" in response.json()["detail"]

    def test_extract_keywords_invalid_request(self):
        """Test keyword extraction with invalid request data"""
        # Missing required field 'text'
        request_data = {
            "top_n": 5
        }
        
        response = client.post("/extract_keywords", json=request_data)
        assert response.status_code == 422  # Validation error

    def test_extract_keywords_invalid_top_n(self):
        """Test keyword extraction with invalid top_n"""
        request_data = {
            "text": "Test text",
            "top_n": -1
        }
        
        response = client.post("/extract_keywords", json=request_data)
        # This might pass validation but should be handled
        assert response.status_code in [422, 200]


class TestEmbedEndpoint:
    @patch("app.main.get_embedding_model")
    def test_embed_success(self, mock_get_model):
        """Test successful embedding generation"""
        mock_model = MagicMock()
        mock_get_model.return_value = mock_model
        mock_embedding = [0.1, 0.2, 0.3, 0.4]
        mock_model.encode.return_value = MagicMock()
        mock_model.encode.return_value.tolist.return_value = mock_embedding

        request_data = {"text": "Test sentence"}

        response = client.post("/embed", json=request_data)

        assert response.status_code == 200
        data = response.json()
        assert "embedding" in data
        assert data["embedding"] == mock_embedding
        mock_model.encode.assert_called_once_with("Test sentence")

    @patch("app.main.get_embedding_model")
    def test_embed_empty_text(self, mock_get_model):
        """Test embedding generation with empty text"""
        mock_model = MagicMock()
        mock_get_model.return_value = mock_model
        mock_embedding = [0.0, 0.0, 0.0]
        mock_model.encode.return_value = MagicMock()
        mock_model.encode.return_value.tolist.return_value = mock_embedding

        request_data = {"text": ""}

        response = client.post("/embed", json=request_data)

        assert response.status_code == 200
        data = response.json()
        assert data["embedding"] == mock_embedding

    @patch("app.main.get_embedding_model")
    def test_embed_error_handling(self, mock_get_model):
        """Test error handling in embedding generation"""
        mock_model = MagicMock()
        mock_get_model.return_value = mock_model
        mock_model.encode.side_effect = Exception("Model error")

        request_data = {"text": "Test text"}

        response = client.post("/embed", json=request_data)

        assert response.status_code == 500
        assert "Model error" in response.json()["detail"]

    def test_embed_invalid_request(self):
        """Test embedding generation with invalid request data"""
        # Missing required field 'text'
        request_data = {}
        
        response = client.post("/embed", json=request_data)
        assert response.status_code == 422  # Validation error


class TestSimilarityEndpoint:
    @patch("app.nlp_utils.get_embedding_model")
    def test_similarity_success(self, mock_get_model):
        """Test successful similarity computation"""
        mock_model = MagicMock()
        mock_get_model.return_value = mock_model
        # Orthogonal unit vectors -> cosine similarity 0 -> mapped to 0.5
        mock_model.encode.return_value = [
            [1.0, 0.0, 0.0],
            [0.0, 1.0, 0.0],
        ]

        request_data = {
            "text_a": "First sentence",
            "text_b": "Second sentence",
        }

        response = client.post("/similarity", json=request_data)

        assert response.status_code == 200
        data = response.json()
        assert "similarity" in data
        assert data["similarity"] == pytest.approx(0.5, abs=0.001)

    @patch("app.nlp_utils.get_embedding_model")
    def test_similarity_empty_text(self, mock_get_model):
        """Test similarity with empty text"""
        mock_model = MagicMock()
        mock_get_model.return_value = mock_model

        request_data = {
            "text_a": "",
            "text_b": "Second sentence",
        }

        response = client.post("/similarity", json=request_data)

        assert response.status_code == 200
        data = response.json()
        assert data["similarity"] == 0.0

    @patch("app.nlp_utils.get_embedding_model")
    def test_similarity_error_handling(self, mock_get_model):
        """Test error handling in similarity computation"""
        mock_model = MagicMock()
        mock_get_model.return_value = mock_model
        mock_model.encode.side_effect = Exception("Model error")

        request_data = {
            "text_a": "First sentence",
            "text_b": "Second sentence",
        }

        response = client.post("/similarity", json=request_data)

        assert response.status_code == 500
        assert "Model error" in response.json()["detail"]

    def test_similarity_invalid_request(self):
        """Test similarity with invalid request data"""
        response = client.post("/similarity", json={})
        assert response.status_code == 422


class TestAPIIntegration:
    """Integration tests for the API endpoints"""
    
    @patch("app.main.is_model_loaded", return_value=True)
    @patch("app.main.ensure_model_loaded", return_value=True)
    def test_api_structure(self, _mock_loaded, _mock_is_loaded):
        """Test that API has correct structure"""
        # Test that endpoints exist and return correct status codes
        health_response = client.get("/health")
        assert health_response.status_code == 200
        
        # Test that endpoints return validation errors for invalid input
        keywords_response = client.post("/extract_keywords", json={})
        assert keywords_response.status_code == 422
        
        embed_response = client.post("/embed", json={})
        assert embed_response.status_code == 422

        similarity_response = client.post("/similarity", json={})
        assert similarity_response.status_code == 422

    def test_cors_headers(self):
        """Test CORS headers if configured"""
        response = client.options("/health")
        # This test depends on CORS configuration
        # Adjust based on your actual CORS setup
        assert response.status_code in [200, 405]  # 405 if OPTIONS not allowed


class TestErrorHandling:
    """Test various error scenarios"""
    
    def test_nonexistent_endpoint(self):
        """Test request to nonexistent endpoint"""
        response = client.get("/nonexistent")
        assert response.status_code == 404

    def test_invalid_method(self):
        """Test invalid HTTP method"""
        response = client.put("/health")
        assert response.status_code == 405

    def test_invalid_content_type(self):
        """Test request with invalid content type"""
        response = client.post(
            "/extract_keywords",
            data="not json",
            headers={"content-type": "text/plain"}
        )
        assert response.status_code == 422


class TestLifespanAndHealth:
    @patch("app.main.ensure_model_loaded", return_value=True)
    def test_lifespan_success(self, _mock_ensure):
        """Test that lifespan context manager completes successfully"""
        from app.main import lifespan
        loop = asyncio.new_event_loop()
        try:
            ctx = lifespan(app)
            loop.run_until_complete(ctx.__aenter__())
            loop.run_until_complete(ctx.__aexit__(None, None, None))
        finally:
            loop.close()

    @patch("app.main.ensure_model_loaded", return_value=False)
    def test_lifespan_failure_raises(self, _mock_ensure):
        """Test that lifespan raises RuntimeError when model fails to load"""
        from app.main import lifespan
        loop = asyncio.new_event_loop()
        try:
            ctx = lifespan(app)
            with pytest.raises(RuntimeError):
                loop.run_until_complete(ctx.__aenter__())
        finally:
            loop.close()

    @patch("app.main.is_model_loaded", return_value=False)
    def test_health_not_loaded(self, _mock_loaded):
        """Test health endpoint returns 503 when model is not loaded"""
        response = client.get("/health")
        assert response.status_code == 503
        assert "not loaded" in response.json()["detail"]


class _FakeTokenizer:
    def encode(self, text, add_special_tokens=False):
        return re.findall(r"\w+|[^\w\s]", text, flags=re.UNICODE)


class _FakeModel:
    """Word-token model: records every batched encode input."""

    max_seq_length = 8
    tokenizer = _FakeTokenizer()

    def __init__(self):
        self.inputs = []

    def encode(self, texts, **kwargs):
        if isinstance(texts, str):
            texts = [texts]
        self.inputs.extend(texts)
        return np.ones((len(texts), 2), dtype=np.float32)


class TestEmbedChunkingFlag:
    @patch("app.main.get_embedding_model")
    def test_embed_off_combines_title_and_text(self, mock_get_model):
        mock_model = MagicMock()
        mock_get_model.return_value = mock_model
        mock_model.encode.return_value = MagicMock()
        mock_model.encode.return_value.tolist.return_value = [0.1, 0.2]

        with patch.dict(os.environ, {}, clear=False):
            os.environ.pop("EMBED_CHUNKING", None)
            response = client.post(
                "/embed", json={"text": "Body text", "title": "My Title"}
            )

        assert response.status_code == 200
        data = response.json()
        assert data["embedding"] == [0.1, 0.2]
        assert "chunks" not in data
        assert "no_content" not in data
        mock_model.encode.assert_called_once_with("My Title Body text")

    @patch("app.main.get_embedding_model")
    def test_embed_on_chunks_and_injects_title(self, mock_get_model):
        model = _FakeModel()
        mock_get_model.return_value = model

        with patch.dict(os.environ, {"EMBED_CHUNKING": "1"}):
            response = client.post(
                "/embed",
                json={
                    "text": "First sentence here. Second sentence here. Third sentence here.",
                    "title": "Note",
                },
            )

        assert response.status_code == 200
        data = response.json()
        assert data["chunks"] >= 2
        assert data["no_content"] is False
        assert data["embedding"] == pytest.approx([2**-0.5, 2**-0.5])
        assert model.inputs
        assert all(value.startswith("Note\n\n") for value in model.inputs)

    @patch("app.main.get_embedding_model")
    def test_embed_long_text_still_chunks_with_chunking_on(self, mock_get_model):
        model = _FakeModel()
        model.max_seq_length = 128
        mock_get_model.return_value = model
        text = "Semantic graph embedding chunk regression sentence. " * 240

        assert 10000 < len(text) <= 20000
        with patch.dict(os.environ, {"EMBED_CHUNKING": "1"}):
            response = client.post(
                "/embed",
                json={"text": text, "title": "Long import"},
            )

        assert response.status_code == 200
        data = response.json()
        assert data["chunks"] > 1
        assert data["no_content"] is False
        assert len(model.inputs) == data["chunks"]
        assert all(value.startswith("Long import\n\n") for value in model.inputs)

    @patch("app.main.get_embedding_model")
    def test_embed_on_stub_note_is_no_content(self, mock_get_model):
        model = _FakeModel()
        mock_get_model.return_value = model

        with patch.dict(os.environ, {"EMBED_CHUNKING": "on"}):
            response = client.post(
                "/embed",
                json={
                    "text": "## [Imported page](https://example.com/page)",
                    "title": "Imported page",
                },
            )

        assert response.status_code == 200
        data = response.json()
        assert data["chunks"] == 0
        assert data["no_content"] is True
        assert model.inputs == ["Imported page"]

    @patch('app.main.extract_keywords')
    def test_extract_keywords_passes_title(self, mock_extract):
        mock_extract.return_value = [("test", "test", 0.5)]

        response = client.post(
            "/extract_keywords",
            json={"text": "Body", "top_n": 5, "title": "T"},
        )

        assert response.status_code == 200
        mock_extract.assert_called_once_with("Body", 5, "T")


class TestDocVectorFlag:
    @patch("app.nlp_utils.get_embedding_model")
    def test_doc_vector_on_uses_structural_chunks(self, mock_get_model):
        from app.nlp_utils import _doc_vector

        model = _FakeModel()
        mock_get_model.return_value = model

        with patch.dict(os.environ, {"EMBED_CHUNKING": "1"}):
            vec = _doc_vector(
                "First sentence here. Second sentence here. Third one.", "T"
            )

        assert vec is not None
        assert model.inputs
        assert all(value.startswith("T\n\n") for value in model.inputs)

    @patch("app.nlp_utils.get_embedding_model")
    def test_doc_vector_off_uses_legacy_word_chunks(self, mock_get_model):
        from app.nlp_utils import _doc_vector

        model = _FakeModel()
        mock_get_model.return_value = model

        env = dict(os.environ)
        env.pop("EMBED_CHUNKING", None)
        with patch.dict(os.environ, env, clear=True):
            vec = _doc_vector("Body words here", "T")

        assert vec is not None
        assert model.inputs == ["T Body words here"]


if __name__ == "__main__":
    pytest.main([__file__, "-v"])


class TestSystemEventEnvelope:
    @patch("app.main.get_embedding_model")
    def test_embed_completed_event_uses_envelope_and_correlation(self, mock_get_model, capsys):
        import json

        mock_model = MagicMock()
        mock_get_model.return_value = mock_model
        mock_model.encode.return_value = MagicMock()
        mock_model.encode.return_value.tolist.return_value = [0.1, 0.2]
        capsys.readouterr()

        response = client.post(
            "/embed",
            json={"text": "secret text that must not be logged"},
            headers={"X-Request-ID": "req-nlp-1"},
        )

        assert response.status_code == 200
        events = [json.loads(line) for line in capsys.readouterr().out.splitlines() if line.startswith("{")]
        completed = [event for event in events if event.get("event") == "nlp.embed.completed"]
        assert completed, events
        event = completed[-1]
        assert event["service"] == "nlp"
        assert event["layer"] == "nlp"
        assert event["request_id"] == "req-nlp-1"
        assert event["data"]["dimensions"] == 2
        assert event["data"]["text_length"] == len("secret text that must not be logged")
        assert "secret text" not in json.dumps(event, ensure_ascii=False)

    @patch("app.main.get_embedding_model")
    def test_embed_failure_event_has_reason_class_not_traceback(self, mock_get_model, capsys):
        import json

        mock_model = MagicMock()
        mock_get_model.return_value = mock_model
        mock_model.encode.side_effect = RuntimeError("sensitive backend detail")
        capsys.readouterr()

        response = client.post("/embed", json={"text": "private note"}, headers={"X-Request-ID": "req-nlp-fail"})

        assert response.status_code == 500
        events = [json.loads(line) for line in capsys.readouterr().out.splitlines() if line.startswith("{")]
        failed = [event for event in events if event.get("event") == "nlp.embed.failed"]
        assert failed, events
        event = failed[-1]
        assert event["request_id"] == "req-nlp-fail"
        assert event["data"]["reason_class"] == "compute_error"
        rendered = json.dumps(event, ensure_ascii=False)
        assert "private note" not in rendered
        assert "sensitive backend detail" not in rendered

    @patch("app.main.is_model_loaded", return_value=False)
    def test_health_unready_event_uses_envelope(self, _mock_loaded, capsys):
        import json

        capsys.readouterr()
        response = client.get("/health", headers={"X-Request-ID": "req-health-1"})
        assert response.status_code == 503
        events = [json.loads(line) for line in capsys.readouterr().out.splitlines() if line.startswith("{")]
        unready = [event for event in events if event.get("event") == "nlp.model.unready"]
        assert unready, events
        event = unready[-1]
        assert event["request_id"] == "req-health-1"
        assert event["data"]["error_class"] == "model_not_loaded"
        assert "model_name" in event["data"]
