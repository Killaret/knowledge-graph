import asyncio
import logging
import os
import secrets
import time
from concurrent.futures import ThreadPoolExecutor
from contextlib import asynccontextmanager
from functools import partial

from fastapi import Depends, FastAPI, HTTPException, Request, Security
from fastapi.exceptions import RequestValidationError
from fastapi.responses import JSONResponse
from fastapi.security import APIKeyHeader
from fastapi.encoders import jsonable_encoder

from .core.chunking import ChunkingParams, chunk
from .core.normalization import PIPELINE_VERSION, NormalizationParams, normalize
from .models import (
    EmbedRequest,
    EmbedResponse,
    ExtractKeywordsRequest,
    ExtractKeywordsResponse,
    Keyword,
    NormalizedChunk,
    NormalizeMetrics,
    NormalizeRequest,
    NormalizeResponse,
    SimilarityRequest,
    SimilarityResponse,
)
from .systemlog import emit_system_event
from .nlp_utils import (
    EXTRACTOR_NAME,
    HF_CACHE,
    MODEL_NAME,
    _hf_offline_enabled,
    _chunk_max_tokens,
    _chunk_token_counter,
    _combined_text,
    _embed_chunking_enabled,
    _normalization_min_cosine,
    compute_chunked_embedding,
    compute_similarity,
    ensure_model_loaded,
    extract_keywords,
    get_embedding_model,
    is_model_loaded,
)

logging.basicConfig(level=logging.INFO)
logger = logging.getLogger(__name__)

INTERNAL_AUTH_HEADER = "X-Internal-Auth"


def configured_internal_token() -> str | None:
    token = os.environ.get("NLP_INTERNAL_TOKEN")
    if token is None or token.strip() == "":
        return None
    return token


def validate_internal_token_configuration() -> None:
    if configured_internal_token() is None:
        raise RuntimeError("NLP_INTERNAL_TOKEN must be set and non-empty")


internal_auth_scheme = APIKeyHeader(
    name=INTERNAL_AUTH_HEADER,
    scheme_name="InternalAuth",
    auto_error=False,
    description="Shared internal token required by NLP compute endpoints",
)


def require_internal_token(supplied: str | None = Security(internal_auth_scheme)) -> None:
    expected = configured_internal_token()
    if expected is None:
        raise HTTPException(status_code=503, detail="NLP internal token is not configured")
    if supplied is None or not secrets.compare_digest(
        supplied.encode("utf-8"), expected.encode("utf-8")
    ):
        raise HTTPException(status_code=401, detail="Invalid internal authentication token")


# CPU-heavy NLP work must never run on uvicorn's event loop: one blocked
# inference makes even /health wait. A single-worker executor preserves the
# current serialized model access while keeping the loop responsive.
_NLP_CPU_EXECUTOR = ThreadPoolExecutor(max_workers=1, thread_name_prefix="nlp-cpu")


async def _run_cpu_bound(func, *args, **kwargs):
    loop = asyncio.get_running_loop()
    call = partial(func, *args, **kwargs)
    return await loop.run_in_executor(_NLP_CPU_EXECUTOR, call)


@asynccontextmanager
async def lifespan(app: FastAPI):
    """Preload embedding model on startup so /health and endpoints respond quickly."""
    validate_internal_token_configuration()
    logger.info("Preloading embedding model on startup...")
    if not ensure_model_loaded():
        emit_system_event(
            level="error",
            event="nlp.model.unready",
            msg="embedding model is not ready",
            data={"stage": "startup", "error_class": "model_load_failed", "retryable": False, "model_name": MODEL_NAME, "offline": _hf_offline_enabled(), "cache_present": os.path.isdir(HF_CACHE)},
        )
        raise RuntimeError("Failed to preload embedding model")
    logger.info("Embedding model ready")
    yield


app = FastAPI(title="NLP Service for Knowledge Graph", lifespan=lifespan)


@app.exception_handler(RequestValidationError)
async def validation_exception_handler(request: Request, exc: RequestValidationError):
    if request.url.path == "/embed":
        emit_system_event(
            level="error",
            event="nlp.embed.failed",
            msg="embedding request failed",
            request_id=request.headers.get("x-request-id", ""),
            data={
                "endpoint": "/embed",
                "reason_class": "validation_error",
                "text_length": 0,
                "chunking_enabled": _embed_chunking_enabled(),
                "duration_ms": 0,
                "retryable": False,
            },
        )
    return JSONResponse(status_code=422, content={"detail": jsonable_encoder(exc.errors())})


@app.get("/health")
async def health(request: Request):
    """Health check — model is preloaded at startup."""
    if not is_model_loaded():
        emit_system_event(
            level="error",
            event="nlp.model.unready",
            msg="embedding model is not ready",
            request_id=request.headers.get("x-request-id", ""),
            data={"stage": "health", "error_class": "model_not_loaded", "retryable": True, "model_name": MODEL_NAME, "offline": _hf_offline_enabled(), "cache_present": os.path.isdir(HF_CACHE)},
        )
        raise HTTPException(status_code=503, detail="Embedding model not loaded")
    return {
        "status": "healthy",
        "model_loaded": True,
        "version": "1.0.0",
        "extractor": EXTRACTOR_NAME,
    }


@app.post("/extract_keywords", response_model=ExtractKeywordsResponse, dependencies=[Depends(require_internal_token)])
async def extract_keywords_endpoint(req: ExtractKeywordsRequest):
    try:
        keywords = await _run_cpu_bound(extract_keywords, req.text, req.top_n, req.title)
        return ExtractKeywordsResponse(
            extractor=EXTRACTOR_NAME,
            keywords=[
                Keyword(keyword=lemma, surface=surface, weight=w)
                for lemma, surface, w in keywords
            ],
        )
    except Exception as e:
        logger.exception("Error extracting keywords")
        raise HTTPException(status_code=500, detail=str(e))


@app.post("/embed", response_model=EmbedResponse, response_model_exclude_none=True, dependencies=[Depends(require_internal_token)])
async def embed_endpoint(req: EmbedRequest, request: Request):
    request_id = request.headers.get("x-request-id", "")
    started_at = time.perf_counter()
    try:
        def compute_embedding():
            model = get_embedding_model()
            if _embed_chunking_enabled():
                vec, chunk_count, no_content = compute_chunked_embedding(
                    model, req.text, req.title
                )
                return {
                    "embedding": vec.tolist(),
                    "chunks": chunk_count,
                    "no_content": no_content,
                }
            return {"embedding": model.encode(_combined_text(req.text, req.title)).tolist()}

        payload = await _run_cpu_bound(compute_embedding)
        data = {
            "endpoint": "/embed",
            "dimensions": len(payload.get("embedding") or []),
            "text_length": len(req.text or ""),
            "chunking_enabled": _embed_chunking_enabled(),
            "duration_ms": int((time.perf_counter() - started_at) * 1000),
        }
        if "chunks" in payload:
            data["chunks"] = payload["chunks"]
        if "no_content" in payload:
            data["no_content"] = payload["no_content"]
        emit_system_event(
            level="info",
            event="nlp.embed.completed",
            msg="embedding completed",
            request_id=request_id,
            data=data,
        )
        return EmbedResponse(**payload)
    except Exception as e:
        emit_system_event(
            level="error",
            event="nlp.embed.failed",
            msg="embedding request failed",
            request_id=request_id,
            data={
                "endpoint": "/embed",
                "reason_class": "compute_error",
                "text_length": len(req.text or ""),
                "chunking_enabled": _embed_chunking_enabled(),
                "duration_ms": int((time.perf_counter() - started_at) * 1000),
                "retryable": True,
            },
        )
        logger.exception("Error computing embedding")
        raise HTTPException(status_code=500, detail=str(e))


@app.post("/normalize", response_model=NormalizeResponse, dependencies=[Depends(require_internal_token)])
async def normalize_endpoint(req: NormalizeRequest):
    """NLP-4: one deterministic normalization pass + structural chunks.
    Returns the normalized artifact for the backend to store in Mongo —
    the source note text is never modified."""
    try:
        def compute_normalization():
            model = get_embedding_model()
            token_counter = _chunk_token_counter(model)

            def embed_fn(texts):
                return model.encode(list(texts), convert_to_numpy=True)

            result = normalize(
                req.text,
                NormalizationParams(
                    min_cosine=_normalization_min_cosine(),
                    embed_fn=embed_fn,
                    token_counter=token_counter,
                ),
            )
            chunks = chunk(
                result.normalized_text,
                ChunkingParams(
                    token_counter=token_counter,
                    target_tokens=256,
                    max_tokens=_chunk_max_tokens(model),
                    title=req.title or None,
                ),
            )
            return result, chunks

        result, chunks = await _run_cpu_bound(compute_normalization)
        return NormalizeResponse(
            normalized_text=result.normalized_text,
            chunks=[
                NormalizedChunk(
                    idx=c.idx,
                    text=c.text,
                    heading_path=c.heading_path,
                    char_span=[c.char_span[0], c.char_span[1]],
                    token_count=c.token_count,
                    kind=c.kind,
                    forced_split=c.forced_split,
                )
                for c in chunks
            ],
            metrics=NormalizeMetrics(**result.metrics),
            rolled_back=result.rolled_back,
            rollback_reason=result.rollback_reason,
            skipped=result.skipped,
            pipeline_version=PIPELINE_VERSION,
        )
    except Exception as e:
        logger.exception("Error normalizing note")
        raise HTTPException(status_code=500, detail=str(e))


@app.post("/similarity", response_model=SimilarityResponse, dependencies=[Depends(require_internal_token)])
async def similarity_endpoint(req: SimilarityRequest):
    try:
        similarity = await _run_cpu_bound(compute_similarity, req.text_a, req.text_b)
        return SimilarityResponse(similarity=similarity)
    except Exception as e:
        logger.exception("Error computing similarity")
        raise HTTPException(status_code=500, detail=str(e))
