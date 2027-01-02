# Architecture Summary: Knowledge Graph SaaS

> **Scope note (DOC-AUDIT-2, 2026-09-26):** this document describes the **target SaaS**
> architecture. Not implemented in current code: PostgreSQL RLS and `tenant_id`
> (no tenant concept — release 1.0 is single-user, decision 67), permission claims
> in JWT (tokens carry `user_id`/`login`/`role` only), circuit breakers
> (`sony/gobreaker` is not a dependency), TLS termination (dev stack is plain HTTP,
> `sslmode=disable`), MongoDB TTL audit retention job. Items awaiting owner's
> decision are listed in `docs/tasks/DOC-AUDIT-2-register.md`.

## Executive Summary

The Knowledge Graph platform is a **multi-tenant SaaS application** built on **Clean Architecture principles** with a **Go backend** and **Svelte frontend**. The architecture prioritizes:

1. **Data Isolation**: PostgreSQL Row-Level Security (RLS) is designed to enforce tenant boundaries *(not implemented — see scope note)*
2. **Scalability**: CQRS-Lite pattern separates read/write concerns; Redis (Asynq) queues enable async processing
3. **Resilience**: Circuit breakers and fallback strategies *(planned; `sony/gobreaker` is not a dependency — DOC-AUDIT-2)*
4. **Compliance**: Audit logging is partially in place — the `audit_log` table and `AuditLogModel` exist, but no code path writes to it (DOC-AUDIT-2, 2026-09-26); the "90-day retention" job is not implemented

### Key Architectural Decisions

| Decision | Rationale |
|----------|-----------|
| **Shared Database + RLS** | Accept RLS complexity to avoid DB-per-tenant operational overhead *(RLS not implemented — single-user scope, decision 67)* |
| **CQRS-Lite (Single DB)** | Optimize read/write paths without event sourcing complexity |
| **MongoDB for Drafts/Artifacts** | Write-heavy derived data isolated from transactional DB |
| **Rich Domain Model** | Business logic in entities, not anemic services |
| **Defense in Depth** | App-layer auth checks (RLS policies as last line — not implemented) |

## C4 Container Diagram

```mermaid
C4Container
    title Container Diagram - Knowledge Graph SaaS
    
    Person(user, "User", "Knowledge worker accessing notes")
    
    System_Boundary(saas, "Knowledge Graph SaaS") {
        Container(frontend, "Svelte SPA", "SvelteKit, TypeScript", "Note editor, graph visualization, search")
        
        Container(backend, "Go API", "Go 1.26, Gin", "Business logic, CQRS handlers, auth")
        
        ContainerDb(postgres, "PostgreSQL", "pgvector/pgvector:pg16", "Notes, links, users<br/>transactional")
        
        ContainerDb(mongo, "MongoDB", "MongoDB 7", "Draft autosaves, NLP artifacts, quality logs<br/>TTL expiry")
        
        Container(redis, "Redis", "Redis 7", "Asynq job queues, graph cache<br/>rate limiting, event Pub/Sub")
        
        Container(worker, "Background Workers", "Go", "Audit log persistence<br/>Draft sync, cleanup jobs")
    }
    
    System_Ext(jwt, "JWT Library", "golang-jwt/v5<br/>JWT issuance")
    System_Ext(nlp, "NLP Service", "Python FastAPI + sentence-transformers<br/>Embedding generation")
    
    Rel(user, frontend, "Uses", "HTTPS")
    Rel(frontend, backend, "API calls", "HTTPS/JSON, Bearer JWT")
    Rel(frontend, jwt, "Authenticates", "JWT")
    
    Rel(backend, postgres, "Read/Write", "SQL")
    Rel(backend, mongo, "Write drafts/artifacts", "BSON")
    Rel(backend, redis, "Enqueue jobs", "Asynq")
    Rel(backend, redis, "Cache / rate limiting", "GET/SET")
    Rel(backend, nlp, "Generate embeddings", "HTTP")
    
    Rel(worker, postgres, "Process jobs", "SQL")
    Rel(worker, mongo, "Persist artifacts/quality logs", "BSON")
    Rel(worker, redis, "Dequeue jobs", "Asynq")
    
    UpdateLayoutConfig($c4ShapeInRow="3", $c4BoundaryInRow="1")
```

## Data Flow: User Saves Draft

```mermaid
sequenceDiagram
    actor User
    participant Browser as Svelte SPA
    participant API as Go API
    participant Auth as Auth Middleware
    participant Redis as Redis Queue
    participant Mongo as MongoDB Drafts
    participant Postgres as PostgreSQL
    participant Worker as Background Worker

    User->>Browser: Types in note editor
    loop Every 30 seconds
        Browser->>API: POST /api/v1/notes/:id/draft
        Note over API: JWT validation
        API->>Auth: Extract user_id from JWT
        Auth-->>API: user_id
        API->>Mongo: Upsert draft document
        Mongo-->>API: Saved
        API-->>Browser: 200 OK
    end

    User->>Browser: Clicks "Publish"
    Browser->>API: POST /api/v1/drafts/:draft_id/sync
    API->>Mongo: Load draft by ID
    Mongo-->>API: Draft document
    
    API->>Auth: Check auth (JWT valid, user owns note)
    Auth-->>API: Authorized
    
    API->>Postgres: BEGIN TRANSACTION
    API->>Postgres: INSERT/UPDATE notes
    Postgres-->>API: Note persisted
    
    API->>Redis: Enqueue embedding job
    Redis-->>API: Job queued
    API->>Mongo: Delete draft (best effort)
    API->>Postgres: COMMIT
    
    API-->>Browser: 201 Created {note_id}
    
    Worker->>Redis: Dequeue compute:embedding (Asynq)
    Redis-->>Worker: Job payload
    Worker->>Postgres: Load note content
    Postgres-->>Worker: Note data
    Worker->>NLP: POST /embed (nlp-service, sentence-transformers)
    NLP-->>Worker: embedding vector
    Worker->>Postgres: Save embedding
```

## Technology Stack

| Layer | Technology | Purpose |
|-------|------------|---------|
| **Frontend** | SvelteKit + TypeScript | SPA with graph visualization |
| **API** | Go 1.26 + Gin | REST API, CQRS handlers |
| **Domain** | Pure Go structs | Rich entities, value objects |
| **Primary DB** | pgvector/pgvector:pg16 | Notes, links, users |
| **NoSQL** | MongoDB 7 | Draft autosaves, NLP artifacts, quality logs |
| **Cache/Queue** | Redis 7 | Asynq job queues, graph cache, rate limiting |
| **Auth** | golang-jwt/v5 | JWT issuance, signing, validation |
| **Embeddings** | NLP Service (Python FastAPI + sentence-transformers) | Vector generation |

## Security Architecture

### Defense in Depth Layers

```
┌─────────────────────────────────────┐
│  Layer 4: PostgreSQL RLS          │
│  - target SaaS, NOT IMPLEMENTED     │
│    (DOC-AUDIT-2, 2026-09-26)        │
├─────────────────────────────────────┤
│  Layer 3: Authorization             │
│  - JWT role claim (admin/member)    │
│  - Resource ownership checks        │
├─────────────────────────────────────┤
│  Layer 2: Authentication            │
│  - golang-jwt validates JWT         │
│  - Token expiration enforced          │
├─────────────────────────────────────┤
│  Layer 1: Transport Security        │
│  - CORS policy restrictions         │
│  - TLS termination: not configured  │
│    in dev/personal stacks           │
└─────────────────────────────────────┘
```

### JWT Claims Structure

```json
{
  "sub": "user-uuid-123",
  "iss": "knowledge-graph",
  "user_id": "user-uuid-123",
  "login": "user",
  "role": "member",
  "token_type": "access",
  "jti": "token-uuid",
  "iat": 1705312800,
  "nbf": 1705312800,
  "exp": 1705399200
}
```

(`backend/internal/auth/jwt.go` — `TokenClaims`: `UserID`, `Login`, `Role`, `TokenType` plus
registered claims. No `tenant_id` or `permissions` array — target-SaaS fields.)

## Data Lifecycle

### Soft Delete Flow

```mermaid
stateDiagram-v2
    [*] --> Active: Create Note
    Active --> SoftDeleted: User deletes
    SoftDeleted --> Active: User restores
    SoftDeleted --> HardDeleted: Cleanup job (default 90 days, `cleanup.go`)
    HardDeleted --> [*]: Data permanently removed
    
    Active --> GDPRDeleted: GDPR erasure request
    GDPRDeleted --> [*]: Immediate hard delete
```

As implemented (NOTE-DELETE-1): `NoteModel.DeletedAt` is `gorm.DeletedAt`, so all
GORM note queries auto-filter trashed rows; raw SQL paths (`note_embeddings`,
`note_keywords`, tag joins, similarity candidates, `note_recommendations`
targets) filter `deleted_at IS NULL` explicitly, and the restore route's
access check reads the trash through `FindByIDIncludingDeleted`. `Delete`/`DeleteBatch` run one transaction that soft-deletes the
note and its still-live links, stamping `links.deleted_via_note_id` so
`Restore` revives exactly the links that went down with the note — and only
once both endpoints are alive again. A link removed on its own is a hard
delete and never resurfaces. The worker schedules `cleanup:soft_deleted`
daily; `PurgeDeletedBefore` hard-deletes notes past the 90-day horizon and
their links through the FK cascade. Deletion publishes `NoteDeleted`,
restoration `NoteUpdated`, so graph-service refreshes `note_links_closure`
through the regular event flow.

### Draft Synchronization

```mermaid
stateDiagram-v2
    [*] --> Editing: User opens editor
    Editing --> DraftSaved: Autosave (MongoDB)
    DraftSaved --> DraftSaved: Continue editing
    DraftSaved --> Published: User clicks Publish
    Published --> PostgresSync: Sync to PostgreSQL
    PostgresSync --> DraftDeleted: Remove from MongoDB
    DraftDeleted --> [*]: Draft lifecycle complete
    
    DraftSaved --> Abandoned: 7 days no activity
    Abandoned --> [*]: TTL cleanup (MongoDB index on updated_at)
```

## Performance Characteristics

| Operation | Latency Target | Implementation |
|-----------|----------------|----------------|
| Draft autosave | < 100ms | MongoDB direct write |
| Note publish | < 500ms | Postgres transaction |
| Query list | < 200ms | CQRS query handler + indexes |
| Permission check | < 10ms | JWT claims (no DB hit) |
| Embedding generation | < 2s | Async worker, not blocking |

## Automatic (Gamma) Links

- After a `compute:embedding` task stores a note's embedding, the worker runs `GammaLinkGenerator` (`internal/application/recommendation`): up to `maxOutDegree = 2` nearest neighbours above `GAMMA_LINK_MIN_SCORE` (default `0.6`, env → `knowledge-graph.config.json` → `config.go`) become `links` rows with `source_type = 'gamma'`, `link_type = 'related'`, weight = cosine score.
- **Reviewable and unavailable imports are excluded end to end (AUTHWALL-1/2).** Import-created rows carry explicit provenance in `notes.is_imported` (migration 043); manual notes never acquire that flag merely because they contain `source_url` or an import-looking first line. A note with `content_status = 'unavailable'` or `'needs_review'` never gets an embedding: the worker purges any stale row and returns before the NLP call, so no gamma generation follows. The embedding repository applies one predicate (`COALESCE(content_status, '') NOT IN ('unavailable', 'needs_review')`) in corpus enumeration, the recompute scan and both sides of the similarity joins, so the invariant holds even while a stale embedding row exists. Only the explicit `reviewed` decision clears a reviewable note and schedules recomputation. Operations detail: `docs/operations/AUTHWALL.md`.
- Self-links and unordered pairs already linked by a live `related` row (manually or by gamma, in either direction) are skipped, so the pass is idempotent; manual links are never modified. A batch run also reserves pairs selected earlier in the same run, so the two endpoints cannot nominate each other into duplicate rows. Direction of a gamma/related row carries no semantic meaning; newly generated rows use the deterministic canonical orientation smaller note UUID → larger note UUID (LINK-PAIR-1). Migration 040 soft-deletes legacy duplicate live gamma rows, keeping the highest weight and using the smallest row UUID as the stable tie-breaker.
- **Three states of a pair** (LINKS-2): a gamma proposal can be confirmed by a manual `POST /links` on the same pair — the existing row is promoted to `source_type='user'` (HTTP 200, same id and `created_at`) and keeps its origin in `metadata.gamma = {"score": <proposed weight>, "generated_at": <row created_at>}`. Deleting a gamma link — or a promoted one — writes one normalized rejection into `link_suppressions` and removes every live gamma/related row of that unordered pair, not only the requested direction (`link_type` NULL = "no link at all"); manual rows on the pair are not removed by this gamma cleanup. The generator skips rejected pairs in both directions, and a manual link on a rejected pair lifts the rejection in the same transaction. Note deletion cascades its rejections.
- Each created link produces a `LinkCreated` event on the graph channel — graph-service invalidates caches and schedules a debounced async refresh of `note_links_closure` (one REFRESH per burst of events) — and a refresh-recommendations task is enqueued for the source and each target.
- The out-degree cap exists because every edge adds reachable pairs to `note_links_closure`. Migration 033 bounds the view: BFS levels deduped per `(ancestor, descendant, distance)` up to depth 5 (the consumers' max), weight = max product over shortest paths; the stored `path` column was dropped — the path between two notes is computed on demand (`GetShortestPath`).
- Threshold `0.6` and degree `2` are the cautious start of the W-1-recommended range (0.55–0.6 cosine, degree 2–3) — derived from the autolink precision curve on the `folder_path` ground truth, see `docs/tasks/W-1-eval-findings.md`. Recalibration on a real corpus is part of MODEL-1 follow-up.
- Regeneration after a model change: `go run ./cmd/gamma-links-regenerate --dry-run` reports how many gamma links would be deleted and created and how many candidates were discarded by recorded rejections; without the flag it deletes only `source_type='gamma'` rows and regenerates for notes that have an embedding for the current model and carry neither `unavailable` nor `needs_review`.

## Graph Clustering Engine (P11-4, slice 1)

- `services/graph-service/internal/engine` contains a pure in-memory clustering core. Slice 1 does not wire it into layout responses, Redis snapshots, the forced-recompute command, or the UI; those are later P11-4 slices.
- Edge weight is `w(i,j) = alpha · sem(i,j) + beta · rel(i,j)`. `sem` is the **raw cosine** of note embeddings (not the NLP `/similarity` endpoint's `(cos+1)/2` scale), restricted to positive similarities at or above `tau` and to each note's `k` nearest neighbours; an undirected pair is semantic when either endpoint selects it. `links.weight` is excluded because the link-weight pipeline derives it from text similarity too.
- `rel = base(link_type) · origin(source_type)`. Multiple rows on one unordered pair contribute only the strongest value (maximum, not a sum), direction is ignored, and legacy `reference`/`custom` rows normalize to `related`. A manual link (`source_type='user'`, including a gamma proposal later confirmed by the user) may create an edge without semantic support. A gamma/auto/unknown non-user link alone cannot create one; it only strengthens a semantic or manual edge. Classification uses `source_type`, never the broader gamma-origin metadata.
- Louvain is implemented locally and deterministically: notes/edges are canonicalized by id, parallel edges are summed in a fixed order, neighbour and community traversal is sorted, node order is a local xorshift permutation of the configured seed, and there is no wall-clock or global randomness. The first Louvain layer is the subcluster level and the second layer is the cluster level — the “previous layer of the same calculation” relation in P11-4. If the graph cannot aggregate, the two product levels legitimately degenerate to the same partition.
- Exactly two product levels are emitted. Every subcluster is wholly contained in its parent cluster; the grouping code enforces that invariant even if a future Louvain change breaks nesting upstream.
- Cluster and subcluster ids are inherited independently by one-to-one largest note-set overlap with deterministic tie-breaking. Unmatched groups receive deterministic UUID-shaped ids derived from SHA-256 over the level namespace and sorted member ids. Persistence of the previous partition is a later integration slice.

## Graph Clustering Naming and Renames (P11-4, slice 3)

- Automatic names are 2–3 keywords by TF-IDF over `note_keywords` lemmas, rendered in the surface form: clusters score against the whole partitioned graph, subclusters against their parent cluster only. tf is the count of member notes carrying the lemma, idf is unsmoothed `ln(N/df)` — so a lemma present in every corpus document scores exactly zero and is **excluded**, not merely outranked: zero-contrast words in a name are noise the user reads as information. Ties break on tf then alphabetically; the surface form most frequent among members wins, alphabetical on ties.
- Names are a present-time projection, not a partition fact: the clustering service recomputes them on every call — memo hit and served-layout cache hit included — because keyword re-extraction and user renames do not move the partition input fingerprint. A cache hit reconstructs memberships from the cached clustered nodes only for naming; it does not reload the graph or recompute the partition. The memoized result never carries names; keyword/rename storage failures surface as errors rather than silently nameless graphs.
- User renames live in PostgreSQL `cluster_names` (migration 044), keyed by visibility scope + cluster id — user data, not cache, so they survive Redis flushes; id inheritance carries them across recomputation. `PUT /api/v1/graph/clusters/{id}/name` on graph-service writes the caller's own scope and invalidates the scope's served layouts; the public scope is not writable. An id outside the caller's current partition is rejected with `404` rather than creating an orphaned rename row, and ids dissolved later never materialize phantom metadata.
- Criterion-9 measurement: the pure engine benchmark remains ~180 ms, but that is not the product measurement. On the isolated P11-4 stack (2027-01-02, `GRAPH_FULL_LIMIT=1000`, real PostgreSQL/Redis/HTTP serving) the storage-shaped 1000-note fixture measured cold `/graph/full` recomputes at 569.8/420.4/389.3 ms — median 420.4 ms, worst 569.8 ms — a warm HTTP cache hit at 38.2 ms, and the documented `clustering-recalc` command at 694.8 ms end-to-end (477.2 ms inside the scope). The raw report is `docs/tasks/P11-4-scale-measurement.json`; the budget guard `graph_service.clustering.recompute_budget_seconds` (2.0) logs a warning naming the scope when a recompute crosses it and never changes results.

## Graph Clustering Serving and Frontend (P11-4, slices 2 and 4)

- Serving: `/graph/full` and `/graph/delta` carry `cluster_id`/`subcluster_id` on every node plus `clusters`/`subclusters` metadata lists (id, parent, name, color, size). Partitions are computed per visibility scope (user id, `public`, `skip-auth`) because the visible note set differs; only the canonical capped full graph persists partitions. The served-data hash covers membership and metadata, so a recomputation or rename surfaces through the ordinary delta path — updated nodes carry their membership, and the delta carries the cluster lists. The machine-readable HTTP contract is `services/graph-service/openAPI.yaml`.
- The gRPC streaming contract carries neither cluster metadata nor cluster-aware delta fields. Its full-layout, snapshot and delta entries use separate Redis namespaces (`grpc-full`, `grpc-snapshot`, `grpc-delta`): an unclustered gRPC warmup can never become the HTTP full-layout cache, while scope invalidation clears both protocols' current pointers and delta caches.
- Recalculation is event-driven with a 5 s debounce (SYNC-1 A2: no recompute button anywhere) plus a lazy safety net on serve when the input fingerprint moved; `go run ./cmd/clustering-recalc` forces it, `-force=false` is a cheap warm-up. Input and membership fingerprints are separate hashes: keyword re-extraction or a rename must not recompute the partition, while a changed embedding set must.
- Frontend (`P11-4 F0-F5`, mockup `docs/product/mockups/graph-p11-4.html`): the cluster color IS the note's color — a single resolver `lightNodeColor` in `entities/graph-canvas/lib/light/clusters.ts` feeds glyphs, captions, thread endpoints and the far-zoom dot; type keeps encoding shape/size/brightness only, links keep their pre-P11-4 meaning (manual blends endpoints, dependency gold, cycles red, recommendations pale on hover). Without cluster data the light style renders exactly as before.
- Clouds are one low-alpha radial gradient per node additively merged (`globalCompositeOperation = "lighter"`), drawn in world space under links and nodes; semantic zoom is normalized as `z = k/fitK` with the thresholds in `knowledge-graph.config.json` (`frontend.graph.2d.clusters`: dissolve 3.2, cluster names below 1.1, subcluster names in the 0.98-1.82 band). Cloud geometry is cached while the simulation is stable; color strings are built once per hue per frame, not per node. Hover/selection focus dims the layer instead of letting it compete with the lit neighbourhood.
- The legend (`features/graph-ui/ClusterLegend.svelte`) is a view concern: the "only this cluster" filter dims non-members in place through the render path and never deletes data from the store; the layer toggle hides clouds and names without touching the graph; rename goes through `PUT /api/v1/graph/clusters/{id}/name` with the server error shown explicitly. In list view notes group into per-cluster columns sorted by celestial type rank then title (`features/home-page/cluster-list.ts`), the unclustered bucket last; the existing morph lands notes in their column because positions are real DOM geometry, and clouds/names are suppressed during the transition. Without cluster data the flat card grid and the card morph stay exactly as before.

## NLP Embedding Pipeline (CHUNK-1)

- `nlp-service/app/core/chunking.py` is a pure module (no FastAPI/model/I/O):
  `chunk(text, params) -> list[Chunk]` splits structure-first (headings, code
  fences, tables — atomic while they fit), then sentences, then clauses
  (`;:,`), with a hard `max_tokens` invariant and `forced_split` marking.
  Each chunk carries `idx`, `text`, `heading_path`, `char_span` (exact source
  offsets), `token_count`, `kind`. `aggregate(vectors)` = mean + L2 normalize.
- Feature flag `EMBED_CHUNKING` (env, compose default `1` since MODEL-2
  `cb8a0a6`, wired in all compose files; the bare-service env fallback in
  `nlp_utils.py` stays `0` — it applies only when no compose file sets the
  variable):
  - `off` — `/embed` and the keyword `_doc_vector` behave exactly as before;
    the worker sends `content`/`title` as separate fields and the service
    recombines them into the legacy `title + " " + content` string.
  - `on` — `/embed` chunks the text, runs one batched `encode`, averages +
    L2-normalizes, and adds `chunks`/`no_content` to the response; the note
    title is injected into every chunk's model input; heading-link stubs
    (`## [title](url)`) produce zero chunks and embed the title only.
    `_doc_vector` uses the same structural chunker under the flag.
- **Status:** MODEL-2 (`cb8a0a6`, 2026-09-30) activated the pipeline by
  default — `EMBED_CHUNKING=1` and `NLP_PIPELINE_ENABLED=true` in all compose
  files and `.env.example`; the model itself stayed
  `paraphrase-multilingual-MiniLM-L12-v2` (owner decision 88, variant D), and
  corpus measurements must be re-run after NOTE-QUALITY-1 changes the input
  corpus — see `docs/tasks/CHUNK-1-structure-aware-chunker.md`.

## NLP Normalization Pipeline (NLP-4)

- `nlp-service/app/core/normalization.py` is a pure module (no FastAPI/model/
  I/O): `normalize(text, params)` runs **one deterministic pass** over a
  ruleset ported from `scripts/measure_normalization.py` — boilerplate lines
  (cookies, subscribe, share, footer, read-more), bare URL lines, navigation
  runs (>=3 consecutive short unpunctuated lines), near-duplicate lines,
  whitespace collapse. Inputs shorter than `min_chars` (100) pass through
  untouched (`skipped=True`).
- Two safety guards roll the result back to the source text: length
  (`len(result) < min_chars` -> `too_short`) and cosine similarity
  (`cos(emb(result), emb(source)) < min_cosine` -> `low_cosine`). The embed
  function is injected, so the guard is unit-testable without a model.
- `POST /normalize` (nlp-service) accepts `{text, title}` and returns
  `normalized_text`, `chunks` (CHUNK-1 chunker), `metrics` (raw/norm tokens,
  compression, iterations=1, `emb_cosine`, `stop_reason`), `rolled_back`,
  `rollback_reason`, `skipped`, `pipeline_version="norm-v1"`. The endpoint is
  stateless — persistence is the backend worker's job.
- MongoDB collection `nlp_artifacts` stores the derived form:
  `{note_id, source_hash (sha256 title+content), pipeline_version,
  model_version, normalized_text, chunks[], metrics, rolled_back,
  rollback_reason, status: current|superseded, created_at}`. Index
  `(note_id, pipeline_version, status)` with a partial unique index on
  `current`; `(note_id)` index serves the deletion cascade.
- Worker task `nlp:normalize`: fetch note -> compute source hash -> skip
  when the current artifact already matches -> call `/normalize` ->
  `SaveCurrent` (supersedes the previous current document when
  `nlp.history.enabled`, deletes it otherwise). Deleting a note enqueues
  `nlp:artifacts_cleanup`, which removes all of its artifact documents.
- `notes.content` is sacred: the pipeline never writes back — the artifact
  is a derived projection. Embeddings still use raw `notes.content`;
  switching vectors to the normalized form is deferred to MODEL-2.
- Switches: `nlp.pipeline.enabled` (JSON `nlp.pipeline.enabled` / env
  `NLP_PIPELINE_ENABLED`, default off — no task is enqueued and `/normalize`
  is never called), `nlp.history.enabled` (default on),
  `nlp.normalization.min_cosine` (default 0.7, e5-base scale, recalibrated
  in MODEL-2). Backfill: `go run ./cmd/nlp-artifacts-recompute --dry-run`
  prints create/skip counts; without the flag it enqueues `nlp:normalize`
  for notes with missing or stale artifacts regardless of the pipeline flag
  (explicit operator action).
- **Conditional completeness:** same caveat as CHUNK-1 — the artifacts are
  written but unused until MODEL-2 routes embedding inputs through them,
  and measurements must be re-run after NOTE-QUALITY-1 changes the corpus.
  See `docs/tasks/NLP-4-note-logical-form-normalization.md`.

## Note Quality Pipeline (NOTE-QUALITY-1, stage 1)

- `quality:assess` is enqueued after `nlp:normalize` and after each note
  enrichment task (keywords, embedding, link updates). Manual assessments
  come from `POST /api/v1/notes/{id}/quality/assess` or from
  `quality-recompute`.
- The assessor (`internal/application/quality`) computes deterministic
  signals over the normalized artifact text (raw content when no artifact
  matches the current `source_hash`): volume (`words`, `prose_words`),
  completeness (`ends_with_sentence`, `truncated_by_import`,
  `unclosed_fence`), structure (`headings`, `fragment_share`,
  `max_block_words`), presence of thought (`sentences`, `prose_share`,
  `kind` = stub/collection/text), readiness counters (keywords, links,
  embedding), and `mojibake`. Model-dependent signals (`coherence_min/median`,
  `title_text_similarity`) come through the embedder port and stay `null`
  when the model is unavailable.
- Four weight-free gates produce `verdict ∈ {create, enrich, manual}`:
  `stub` → enrich, `truncated` → enrich, `empty` (no text, no source) →
  manual, `mojibake` → manual. Stage 1 never blocks or mutates the note —
  the record is an indicator only.
- Stop rule per text version (`source_hash`): identical signals suppress a
  new entry; automatic passes are capped at 3, a gate that still holds
  after the third marks `needs_manual_review`. Manual triggers always
  write.
- Storage: the current `nlp_artifacts` document gets a `quality` field
  (`signals, gates, verdict, reasons, attempt, computed_at`,
  `pipeline_version: "quality-v1"`); every assessment is also appended to
  MongoDB `quality_log` (last 10 per note).
- `GET /api/v1/notes/{id}/quality` returns the latest record and the log;
  note authorization applies. Switch `nlp.quality.enabled` (env
  `NLP_QUALITY_ENABLED`, default off): no task is enqueued and the API
  answers `{"enabled": false}`.
- Refetch (user action only, never from the pipeline): preview → apply →
  restore. Apply stores the previous body in `metadata.previous_content`;
  restore puts it back byte-exactly.
- Backfill: `go run ./cmd/quality-recompute --dry-run` prints due/assessed
  counts; `--export <file.jsonl>` dumps ids + hashes + signals with no
  note text (output goes to `work-quality/local/`, gitignored). A real run
  enqueues manual `quality:assess` tasks — the client gate still honours
  `nlp.quality.enabled`.
- See `docs/tasks/NOTE-QUALITY-1-quality-loop.md` for the stage-1 spec.

## Operational Considerations

### Monitoring
- ~~Circuit breaker state changes emit alerts~~ *(circuit breakers not implemented — scope note)*
- Redis queue depth monitored for backlog *(asynqmon/manual redis-cli — see RECOMMENDATION_TROUBLESHOOTING.md; no automated alerting exists)*
- MongoDB TTL expiry tracked for compliance *(TTL index exists on `drafts`; no dedicated monitoring job)*
- ~~RLS policy effectiveness via query plans~~ *(RLS not implemented — scope note)*

### Backup Strategy
- PostgreSQL (personal stack): `backup_scheduler` runs `pg_dump` daily + weekly via cron (retention 7/90 days, optional Yandex.Disk upload — `scripts/devops/backup-personal.*`); **no WAL archiving**
- MongoDB: **no backup** — drafts/artifacts are regenerable
- Redis: **no backup** — queues/cache are ephemeral

### Scaling Vectors
- **Read scaling**: Read replicas for CQRS queries
- **Write scaling**: Shard by tenant_id for MongoDB
- **Worker scaling**: Horizontal pod autoscaler on queue depth

## References

- [ADR 001: Layered Architecture](./decisions/001-layered-architecture.md)
- [ADR 003: Multi-Tenancy Strategy](./decisions/003-multi-tenancy-strategy.md)
- [ADR 009: Resilience Patterns](./decisions/009-resilience-patterns.md)
- [SaaS Database Schema](./SaaS_DATABASE_SCHEMA.md)
