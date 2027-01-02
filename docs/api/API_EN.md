# API Contract — Reading and Trying the Knowledge Graph API

The API contract is a single hand-written OpenAPI file: [`backend/openAPI.yaml`](../../backend/openAPI.yaml).
It is the source of truth — it is *not* generated from code annotations, and a
router-level test (`backend/cmd/server/router_contract_test.go`) fails the build
when a route and the spec drift apart in either direction.

This page is the path from a clean machine to a rendered contract and a Postman
collection. Every URL below was verified against a running stack.

## 1. Bring the stack up

Use the isolated test stack — it is self-contained, disposable, and seeds its own
database:

```powershell
.\scripts\testing\start-test.ps1
.\scripts\testing\seed-test-data.ps1   # optional: 100 seeded notes, links, embeddings
```

This starts PostgreSQL, Redis, MongoDB, the NLP service, the graph service, the
backend and a frontend under the `kg-test-*` names on their own ports. It does
not start your dev or personal data — those stacks stay untouched.

The development stack (`docker compose up -d`) works too, but it needs a filled
`.env` and its own database; for contract exploration the test stack is simpler.

## 2. Pre-built images and the running contract

If you use the deploy compose (`docker-compose.deploy.yml`) with pre-built Docker
Hub images, the image tag selects the contract version you run:

- `main` — the latest green build from the `main` branch; moves on every push.
- `YYYY-MM-DD-<short-sha>` — a frozen release from that commit.

`GET /openapi.yaml` from a running container must match `backend/openAPI.yaml`
from the same commit. If it does not, the image on Docker Hub is behind the
source-of-truth spec. Pin to a dated tag when you want the contract frozen.

## 3. Where to look

Open Swagger UI directly on the backend:

- Test stack: <http://127.0.0.1:18083/swagger/index.html>
- Dev stack: <http://127.0.0.1:9000/swagger/index.html> (direct) or
  <http://127.0.0.1:18080/swagger/index.html> (through the nginx gateway)

The port always comes from the compose file you started — look at the backend's
published port (`"127.0.0.1:18083:8080"` in `docker-compose.test.yml`), not at
this document, if the numbers ever drift.

## 4. The spec file itself

Two ways to the same document:

- From a running server: `GET http://127.0.0.1:18083/openapi.yaml` (200, no auth).
- From the repository before anything is running: `backend/openAPI.yaml`.

The specification is OpenAPI 3.0.3 — deliberately the 3.0 line, because the
embedded Swagger UI and most client generators do not read 3.1 yet.

## 5. Postman

`Import` → `Link` → `http://127.0.0.1:18083/openapi.yaml` (or import the file
from `backend/openAPI.yaml`). Postman generates a collection straight from the
OpenAPI document. **There is no committed Postman collection** — a second copy
of the same contract would drift; the spec is the collection.

## 6. Authentication for probing

Most routes require a token. To get one:

```bash
curl -X POST http://127.0.0.1:18083/api/v1/auth/register \
  -H "Content-Type: application/json" \
  -d '{"login":"me","email":"me@example.com","password":"Secret123!"}'
```

The response carries `access_token`. Send it as `Authorization: Bearer <token>`
on every protected call. In Swagger UI, press **Authorize** and paste the token.

Two routes are open anonymously since the public-read release: `GET
/api/v1/notes/{id}` for public notes, and `GET /api/v1/notes/search` over public
notes only. A `200` without a token on these is intended, not a broken guard —
private notes answer `404` to callers who do not own them, anonymous or not.

## 7. Correlation id

Every API response carries `X-Request-ID`. A client may send its own id in the same header; backend preserves it when it is at most 128 characters and contains only letters, digits, `-`, `_`, `.` or `:`. Missing or malformed values are replaced with a generated UUID, and the effective id is always returned in the response header.

Use this id when comparing browser actions, `[API_LOG]` lines and VERIFY-LOG-1 decision events. It is a correlation key, not an authentication credential.

## 8. What `POST /api/v1/notes` returns

A created note answers `201` with the standard envelope, and the contract spells
the shape out, not just the code:

```json
{
  "data": {
    "id": "550e8400-e29b-41d4-a716-446655440000",
    "title": "Note Title",
    "content": "...",
    "type": "star",
    "metadata": {},
    "created_at": "2026-09-08T12:00:00Z",
    "updated_at": "2026-09-08T12:00:00Z"
  },
  "message": "Resource created successfully"
}
```

The full field list is `components.schemas.Note` in the spec; errors follow
`components.schemas.ErrorResponse` (`code`, `message`, `details[]`) — see
[`API_ERRORS_EN.md`](API_ERRORS_EN.md) for the error catalogue.

## 9. Publishing and unpublishing a note

A note is created **private** by default. The only supported way to change
public visibility is through the dedicated publish endpoints:

```bash
# Make a note public (owner or admin only)
POST /api/v1/notes/{id}/publish

# Revert a note to private
POST /api/v1/notes/{id}/unpublish
```

Both answer with the standard `Note` envelope and set `is_public` accordingly.

**These endpoints are not simple field setters, and that is why they exist.**
Publishing and unpublishing also invalidate the cached public graph and notify the
graph-service subscriber, so a freshly published note appears in the community graph
without waiting for a cache expiry. Setting the column directly — in the database, or
through any future write path that bypasses these routes — would leave the public
graph serving a stale answer. If a new code path ever needs to change visibility, it
must go through the same handlers rather than the column.

Do **not** set `is_public` in `POST /api/v1/notes` or `PUT /api/v1/notes/{id}` —
`createNoteRequest` and `UpdateNoteRequest` do not include the field, and any
`is_public` or `source_url` sent on `PUT` is silently ignored. The public
read endpoints described in section 5 only return notes whose `is_public` is
`true`.

### Import provenance and content status (AUTHWALL-1/2)

Full note responses carry two server-owned fields:

- `is_imported` — explicit provenance. Notes created through bookmarklet,
  mass bookmark import, document/smart import or `POST /api/v1/import/batch`
  are `true`; ordinary
  manual `POST /notes` and `/notes/batch/create` rows are `false` even when the
  user stores `metadata.source_url` or pastes an import-looking first line.
  Clients cannot set the flag directly.
- `content_status` — `null` for normal notes, `needs_review` for a short
  imported capture (less than 200 body runes) with no direct evidence of a
  failed capture, or `unavailable` for direct evidence: the canonical
  login-wall heuristic, an empty captured body, the owner's «за авторизацией»
  annotation, or explicit user rejection.

Both status values are excluded from embeddings and gamma/automatic links. No
embedding is computed while either status is present; a worker that meets such
a note purges the stale embedding row instead. Clearing `needs_review` is what
returns the note to the embedding and gamma pipeline.

`content_status` itself remains **read-only for clients**: sending the field on
`PUT` is ignored. The user decision is the separate optional `reviewed` boolean
on `PUT /api/v1/notes/{id}`:

- omitted — preserve the current status, even when title/content/metadata change;
- `reviewed: true` — clear the status and schedule embedding and link-weight
  recomputation, even if the text itself did not change in the same save;
- `reviewed: false` — explicitly reject the content as `unavailable`.

The reduced search payload does not include these fields; use the full note or
import-task response when rendering review state.

## 10. Graph view: personal and community

The graph is served by **graph-service**, not the main backend, and is reached through
the `/graph-service/api` proxy — `http://127.0.0.1:29091/api/v1/graph/...` when talking
to the test stack directly. The machine-readable contract is
[`services/graph-service/openAPI.yaml`](../../services/graph-service/openAPI.yaml);
`backend/openAPI.yaml` remains the main-backend contract and does not describe these
proxy routes. Graph-service error responses are machine-readable JSON of the shape
`{"error":"…"}` rather than plain text.

```bash
GET /api/v1/graph/full     # the caller's own graph; requires a token
GET /api/v1/graph/public   # the community graph; open to anonymous callers
```

Which one the frontend asks for is a **view mode**, not a consequence of being logged
in. An anonymous visitor always gets `public` and is shown no switcher; an authenticated
user defaults to `personal`, can switch to *Community*, and the choice survives a reload
(`localStorage`). Anonymous callers receive `401` from `full`.

Verified on the test stack: a user with five notes, two of them published, sees five
nodes in `full` and two in `public`, and an anonymous caller sees the same two. The
community graph is what is shared, not a trimmed copy of someone's own.

Every link in these responses carries `id` (the `links` row id — the canvas needs it
for `DELETE /api/v1/links/{id}`), `source_type` (`user`/`gamma`) and `gamma_origin`
(true while the link is gamma **or** was promoted from one — deleting such a link
records a "not related" suppression, so the UI must warn before deleting).

Every **node** in `full`, `public` and the delta stream carries `cluster_id` and
`subcluster_id` (P11-4): the stable id of the cluster the note belongs to in the
caller's visibility scope. Alongside `nodes`/`links` the response data carries
`clusters` and `subclusters` — flat lists of `{id, parent_id, name, color, size}`.
`parent_id` links a subcluster to its cluster; `color` is deterministic from
the stable id (a subcluster keeps its parent's hue), so it survives
recalculation. `name` is automatic — 2–3 keywords with the highest TF-IDF over
lemmas (cluster against the whole graph, subcluster against its parent),
rendered in the surface form as written in the notes and joined with ` · `;
a lemma present in every document of the corpus is zero-contrast and never
names a group. The user rename always wins over the automatic name and
survives recalculation through id inheritance. Cluster ids are stable across
recalculations through largest-intersection inheritance, but they are **not** stable
across visibility scopes: the same note can sit in different clusters in `full` and
`public`. The delta contract extends accordingly — a node whose cluster changed
arrives in `updated_nodes`, and `added/removed/updated_clusters`/`_subclusters`
carry the metadata changes; removed ids are plain string arrays, not metadata
objects. Rooted neighbourhood responses (`/graph/note/:id`)
never carry cluster ids: a partition of a depth-limited induced subgraph is not
the product cluster boundary.

Renaming is a separate method on the graph service:

```bash
PUT /graph-service/api/v1/graph/clusters/{id}/name
Authorization: Bearer <token>

{"name": "моё имя"}
```

`{id}` is a cluster or subcluster id from the caller's own scope; the body is
JSON, 1–200 runes after trimming. An id outside the caller's current partition
is rejected with `404` instead of creating an orphaned rename row. The rename is stored in PostgreSQL
(`cluster_names`, keyed by scope + id) — user data, not cache — the scope's
served layouts are invalidated, and delta clients receive the new name in
`updated_clusters` without a resync. Public scope is not writable: shared
areas have no per-user owner. There is no rename UI button for recomputation
and no endpoint either — recalculation is event-driven; the forced path is the
`clustering-recalc` command documented in `COMMANDS.md`.

The main backend exposes `GET /api/v1/graph/public`, an anonymous route that returns
the public subset. It was renamed from the old `all` path (PUB-3) and has no alias.

## 11. Creating notes in batches

For clients that produce many notes at once — the Java source-text handler, bulk
import — three synchronous routes exist on the main backend:

```bash
POST /api/v1/notes/batch/create   # array of notes, max 50
POST /api/v1/notes/batch/delete   # array of ids
POST /api/v1/import/batch         # notes *and* links between them, max 50 each
```

Two asymmetries are deliberate. `import/batch` accepts links but has **no delete** —
an external source should not be able to erase. The user-facing `batch/create` accepts
no links. `import/batch` marks every created note `is_imported=true`, classifies short
captures, and returns top-level `needs_review` as the number of created notes waiting
for owner review; manual `batch/create` remains `is_imported=false`. Links accepted by
`import/batch` use the same manual-create semantics as
`POST /api/v1/links`: a live gamma row on the unordered pair is promoted or consumed
into the manual row instead of coexisting with it, and a live manual row of the same
type in either direction is a duplicate.

Linking notes that do not exist yet is the open question: the client currently supplies
its own UUIDs in `import/batch`, and a foreign id that already exists is rejected rather
than overwritten. The contract for that is still being decided (see
`docs/tasks/BATCH-1-api-design.md`), so treat it as provisional.

### 10.1 Bookmark import preview (URL-HEADING-1 stage A)

`POST /api/v1/import/bookmarks/preview` accepts `items` (max 50) plus
`options.extract_content`. With extraction enabled each returned item carries the
structured extraction result on top of the dedup fields:

- `title_candidates` — up to 5 candidates in priority order: every `h1` inside the
  content container → `og:title` → `<title>` minus the site suffix → last URL path
  segment. The user picks one; the choice is sent back as `title`.
- `title_source` — always `"rule"` at stage A (NLP ranking is stage B).
- `outline` — extracted page headings `{level, text}`, normalized so the first
  heading is level 2 and the depth is clamped to 6.
- `noise_dropped` — number of noise elements removed from the content container.

The created note's `metadata` keeps `title_candidates`, `title_source`,
`related_links` (≤ 20 http(s) anchors collected from nav/footer/aside, never
rendered into the body) and, when the section budget cut content,
`import_truncated.sections_dropped`. The body budget itself is
`IMPORT_CONTENT_MAX_RUNES` (default 20 000 runes) — see
`docs/operations/CONFIGURATION_EN.md`.

Batch creation runs the same post-processing as single creation — keywords, embeddings,
link weights and recommendations. Mass **import** does not yet enqueue recommendations;
that gap is tracked as IMP-4.

URL fetching is restricted to public `http(s)` destinations. The application layer rejects
localhost, loopback and private-address literals before queuing extraction; the HTTP client
repeats that policy at the network boundary for the initial URL and every redirect target,
and its dialer refuses hosts that resolve only to loopback, private, link-local, CGNAT or
otherwise non-routable addresses. This still permits arbitrary public sites by design — it
is egress filtering against internal-network SSRF, not a domain allowlist.

### 10.2 Document import via the source-text-handler (SMART-CREATE-1)

The Java `source-text-handler` service (contract:
`TZ-Java-source-text-handler-2026-08-30.md` §3/§4) splits a document, a URL or a text
into notes and creates them itself through `POST /api/v1/import/batch`. Two routes
front that pipeline:

```bash
GET  /api/v1/import/document/availability   # {available} — listener wrote source-text-handler:alive
POST /api/v1/import/document                # multipart: type=TEXT|URL|FILE, content, file ≤ 8 MiB
```

`availability` mirrors a Redis liveness key the Java listener is expected to write on
every loop turn (`SET source-text-handler:alive <time> EX 15`); while no listener runs,
the smart-create button stays disabled and `POST` answers `503` with code
`source_text_handler_unavailable` — nothing is queued.

On success `POST` validates the input (non-empty text, `IsAllowedURL` SSRF policy,
8 MiB file cap following `client_max_body_size 10m` in nginx) and pushes the plain-JSON
task of §3 onto `import:document:pending`. The returned `task_id` equals the task's
`correlation_id`; its status lives in the cache for an hour and is read through the
shared `GET /api/v1/import/{task_id}/status`, which since this change serves owned
tasks to their owner only — a foreign task id answers `404`.

The worker drains `import:responses:pending` (§4): `COMPLETED`/`PARTIAL` → `done`
(PARTIAL also reports `raw_chunks_count`), `FAILED` → `failed` with `errors`. The
status `notes` field carries `{id, title, is_imported, content_status, reason}`
references resolved from `note_ids`, and `progress.needs_review` counts the created
notes waiting for owner review. Because the Java service creates notes through
`POST /api/v1/import/batch`, it inherits the same explicit provenance and
classification contract as Go bookmark imports — it must not implement a parallel
length heuristic. A document task with no answer after 10 minutes is swept to
`failed`/`reason: "timeout"` — the timeout is Go-side only, the contract does not
define it.

## 12. Note quality and refetch (NOTE-QUALITY-1 stage 1)

The stage-1 quality pipeline is read-only and indicator-only — it never edits or blocks
a note. Two endpoints expose it:

```bash
GET  /api/v1/notes/{id}/quality          # latest assessment + quality_log entries
POST /api/v1/notes/{id}/quality/assess   # enqueue a manual re-assessment
```

Both share the note's authorization. When `nlp.quality.enabled` is off they answer
`{"enabled": false}` — the frontend hides the quality row entirely. `GET` returns the
latest record (`signals`, `gates`, `verdict` ∈ `create|enrich|manual`, `reasons[]`,
`attempt`, `needs_manual_review`, `pipeline_version`) plus the log; with no assessment
yet, the record is absent. `POST` is not capped by the three-attempt stop rule — a
manual trigger always writes.

Refetch is a **user action**, never part of the pipeline:

```bash
POST /api/v1/notes/{id}/refetch/preview   # extraction preview, note untouched
POST /api/v1/notes/{id}/refetch           # apply; body → metadata.previous_content
POST /api/v1/notes/{id}/refetch/restore   # put previous_content back byte-exactly
```

Preview shows the stage-A extraction result (chosen title, outline, length) without
mutating anything. Apply requires confirmation, accepts an optional `title` override,
and stores the previous body in `metadata.previous_content`; restore uses that field.
A fetch failure leaves the note unchanged. Refetch is offered for `stub`/`truncated`
verdicts when `source_url` is present. Both apply and restore spread their derivative
tasks instead of firing them in one instant: keywords are enqueued immediately,
embedding after one `RECOMMENDATION_TASK_DELAY_SECONDS`, normalize after two — a mass
instant fan-out deadlocked the NLP service on 2026-12-20, so the stagger is deliberate.

## 13. Comets — task fields and the upcoming list (COMET-1 stage A)

A comet is a task ("дело"). Three nullable fields live on the note row itself
(migration 038) — `due_at`, `remind_before_seconds`, `done_at`:

```bash
POST /api/v1/notes        # ...,"due_at":"2026-10-05T10:00:00Z","remind_before_seconds":3600
PUT  /api/v1/notes/{id}   # same fields; absent key keeps the value, null or "" clears it
GET  /api/v1/notes/comets # {overdue, upcoming, undated} — the caller's non-done comets
```

Update semantics are merge-by-presence: an absent key keeps the stored value,
explicit `null` or `""` clears it. `remind_before_seconds`
without a resulting `due_at` is a `400`. `GET /notes/comets` orders dated comets
ascending (most overdue on top) and keeps undated ones in a separate group; done
comets are excluded entirely.

## 13.1 Comet reminders and in-app notifications (COMET-1 stage C)

When a comet has `due_at` + `remind_before_seconds`, saving it enqueues the
asynq task `comet:remind` for `due_at − remind_before_seconds`. The task is
self-checking at fire time — a note that was rescheduled, cleared, completed or
deleted turns the fired task into a no-op, so rescheduling is simply
re-enqueueing on every save. Delivery:

- **In-app** — always. A row in `notifications` (`type: comet_reminder`) with a
  `dedupe_key` (`comet:<note_id>:<remind_at>`) that makes retried/duplicated
  tasks idempotent.
- **Email** — only when SMTP is configured (`SMTP_HOST`); the recipient is the
  note owner's account email. Email failures are logged, not retried into
  duplicates.

```bash
GET  /api/v1/notifications              # {items:[], unread_count} — 50 newest
POST /api/v1/notifications/{id}/read    # 204; 404 for missing or foreign
```

The authenticated application shell polls this endpoint every 15 seconds while
it is open. The bell in the top-right corner carries the unread count and opens
the «Reminders» list; rows can be marked read or used to navigate to the source
note. A reminder that becomes unread between polls — including a comet reminder
whose asynq task fires while the app is open — also raises an in-app toast.
Notifications already unread on the first load are shown in the list rather than
replayed as a popup storm.

## 13.2 «Add to calendar» — .ics export (COMET-1 stage D)

```bash
GET /api/v1/notes/{id}/calendar.ics     # text/calendar download
```

A dated comet downloads as one `VEVENT`: `DTSTART`/`DTEND` are `due_at` in UTC,
`remind_before_seconds` becomes a `VALARM` display trigger. Undated comets
answer `400` — a point-in-time export needs a due date. The frontend fetches the
file with the Bearer token and saves it via a blob URL; a bare `<a href>` cannot
authenticate.

## Notes for maintainers

- The Swagger UI bundle is embedded via `swaggo/gin-swagger` and reads
  `/openapi.yaml`; `/swagger/doc.json` is intentionally empty — the old generated
  `backend/docs` package was removed so the stale spec could not be mistaken for
  the real one.
- Adding or renaming a route without updating `openAPI.yaml` fails
  `go test ./cmd/server` — update the spec in the same commit.
