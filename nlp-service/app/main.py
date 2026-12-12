import asyncio
import logging
from concurrent.futures import ThreadPoolExecutor
from contextlib import asynccontextmanager
from functools import partial

from fastapi import FastAPI, HTTPException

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
from .nlp_utils import (
    EXTRACTOR_NAME,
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
    logger.info("Preloading embedding model on startup...")
    if not ensure_model_loaded():
        raise RuntimeError("Failed to preload embedding model")
    logger.info("Embedding model ready")
    yield


app = FastAPI(title="NLP Service for Knowledge Graph", lifespan=lifespan)


@app.get("/health")
async def health():
    """Health check — model is preloaded at startup."""
    if not is_model_loaded():
        raise HTTPException(status_code=503, detail="Embedding model not loaded")
    return {
        "status": "healthy",
        "model_loaded": True,
        "version": "1.0.0",
        "extractor": EXTRACTOR_NAME,
    }


@app.post("/extract_keywords", response_model=ExtractKeywordsResponse)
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


@app.post("/embed", response_model=EmbedResponse, response_model_exclude_none=True)
async def embed_endpoint(req: EmbedRequest):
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
        return EmbedResponse(**payload)
    except Exception as e:
        logger.exception("Error computing embedding")
        raise HTTPException(status_code=500, detail=str(e))


@app.post("/normalize", response_model=NormalizeResponse)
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


@app.post("/similarity", response_model=SimilarityResponse)
async def similarity_endpoint(req: SimilarityRequest):
    try:
        similarity = await _run_cpu_bound(compute_similarity, req.text_a, req.text_b)
        return SimilarityResponse(similarity=similarity)
    except Exception as e:
        logger.exception("Error computing similarity")
        raise HTTPException(status_code=500, detail=str(e))
