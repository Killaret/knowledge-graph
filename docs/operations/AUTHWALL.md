# AUTHWALL — import provenance and content status operations

Scope of AUTHWALL-2: explicit import provenance, three-state content
classification, exclusion of reviewable/unavailable imports from embeddings and
gamma, review reporting and safe operational marking. Recapture and richer
indication outside the import/edit flow remain post-1.0 — see
`docs/tasks/AUTHWALL-2-classifier-scope-and-mark-guard.md`.

## What the fields are

`notes.is_imported` (migration 043) is explicit provenance:

- `true` — the row was created through bookmarklet, mass bookmark import,
  document import or generic `POST /api/v1/import/batch`;
- `false` — ordinary manual CRUD, including a manual note whose metadata has
  `source_url` or whose content looks like an import.

The flag is written at creation time. Runtime classification must never infer
provenance from content shape; shape is used only in the migration-time legacy
backfill and as a diagnostic in inventory rows.

`notes.content_status` is `NULL` for normal notes. The 1.0 vocabulary is:

- `needs_review` — a short imported capture (less than 200 body runes) that may
  be useful but has no direct evidence of failure;
- `unavailable` — direct evidence of unusable content: canonical authwall
  heuristic, owner annotation «за авторизацией», empty captured body, or an
  explicit user rejection.

Both values exclude the note from embeddings and gamma/automatic links.
Keyword extraction and normalization are allowed to run; the exclusion is
specifically about semantic participation.

## Runtime review flow

Import creation classifies the note before saving it. Import task responses
carry `is_imported`, `content_status`, classifier `reason` for each created
reference, and `progress.needs_review` as the count awaiting owner review.

The user reviews a `needs_review` note in the edit UI:

- `reviewed: true` on `PUT /api/v1/notes/{id}` clears the status and schedules
  embedding/link-weight recomputation even if the text did not change;
- `reviewed: false` marks the capture `unavailable`;
- omitting `reviewed` preserves the status even when the title, content or
  metadata change.

`content_status` itself is never accepted as a client write field. API contract
detail: `docs/api/API_EN.md`, section «Import provenance and content status».

## What the status does

- The embedding worker purges the stale embedding of a flagged note and skips
  the NLP call; no gamma generation follows.
- Every embedding-repository query excludes both statuses with one predicate —
  corpus enumeration, recompute scan and both sides of similarity joins. The
  invariant holds even while a stale embedding row exists; in steady state
  flagged notes carry no embeddings at all.
- Full regeneration (`cmd/gamma-links-regenerate`) therefore rebuilds the
  automatic graph without them. Manual links are never touched.
- Clearing `needs_review` does not compute synchronously in the request; it
  enqueues the ordinary embedding and link-weight jobs, so gamma appears after
  the normal asynchronous pipeline.

## The classifier

Single implementation in `backend/internal/application/contentstatus`, reused
by import creation, inventory, the marking tool and acceptance fixtures.
The classifier requires explicit `is_imported` provenance:

- manual note → normal (`NULL`), regardless of shortness, `source_url` or an
  import-looking first line;
- imported + canonical authwall evidence → `unavailable`;
- imported + owner annotation → `unavailable`;
- imported + empty body → `unavailable`;
- imported + body under 200 runes → `needs_review`;
- imported + substantial body → normal (`NULL`).

Import shape remains visible in inventory rows for diagnosis, but it is not a
runtime provenance substitute.

## Running the inventory

Migration 043 must already be applied to the corpus copy: the inventory reads
`is_imported`. Run it against a COPY of the corpus, never the personal stack;
restore procedure as in
[docs/verify/authwall-inventory-2026-12-31/README.md](../verify/authwall-inventory-2026-12-31/README.md):

```bash
cd backend
go run ./cmd/authwall-inventory \
  --dsn "postgresql://…copy…" \
  --rows /local/outside/git/rows.jsonl \
  --report ./report.md
```

Read-only. The rows artifact carries ids and metrics, no title/content —
local only, never Git. The report is aggregates and belongs in Git. Re-run on
the same copy must print the same reproducibility hash.

AUTHWALL-2 hashes include `is_imported` and both statuses. They are therefore
not comparable with AUTHWALL-1 inventory hashes; create a fresh inventory after
migration 043 instead of reusing an old `--expect-hash` value.

## Marking

`authwall-mark` is safe by default: without `--apply` it is always a dry-run.
An actual write requires all of the following:

```bash
go run ./cmd/authwall-mark \
  --dsn "postgresql://user:pass@host:5432/knowledge_copy?sslmode=disable" \
  --expect-hash <hash from the reviewed inventory> \
  --apply
```

Before writing, the tool:

1. requires `--dsn` explicitly — `DATABASE_URL` is never a fallback target for
   the only bulk writer — and validates that the DSN identifies host and database;
2. refuses host/database/user strings that look like the Personal corpus
   (`personal`, case-insensitive);
3. re-classifies the live corpus and refuses to write unless it reproduces
   `--expect-hash` exactly.

One transaction then writes the classifier's non-empty statuses
(`unavailable` or `needs_review`) and deletes embedding rows for every
excluded note. Nothing else is written; rows the current classifier considers
normal are outside the write set. This is deliberately not a merge mechanism
for later human decisions — see the one-time migration boundary below. New
manual/import creation already writes NULL/normal by omission. After
operational marking, run the ordinary full regeneration
(`cmd/gamma-links-regenerate`) if the reviewed plan changed legacy rows that
already participated in gamma.

`--dry-run` is still accepted for explicitness, but `--apply --dry-run` is a
conflict and exits without writing.

**Regeneration runs are evidenced by the policy line (MODEL-2-REGEN-1).** The
config resolver reads `knowledge-graph.config.json` from the process working
directory first, so a regeneration launched from a stale checkout can silently
run a non-canonical threshold — the 2026-12-31 control run of this workflow did
exactly that (0.6 instead of 0.42) and the error was invisible until pair
forensics. Before trusting any regeneration result, check the startup journal:
the `[Config] Loading JSON config from:` line must show the intended absolute
path, and `Effective gamma policy:` must read `min_score=0.4200` /
`max_neighbors=6` (or an explicitly intended override) with the expected source.
A run whose journal lacks these lines or shows a different effective policy is
not evidence and must be repeated.

**One-time migration boundary.** Run this reclassification only as the planned
migration step, before users start making AUTHWALL-2 review decisions. The
inventory hash binds the corpus content; it cannot distinguish a legacy
`unavailable` row awaiting reclassification from a later explicit user decision
with the same stored value. After review decisions exist, do not re-run the
bulk tool as a repair mechanism — create a new reviewed migration plan instead.

## Evidence

[docs/verify/authwall-inventory-2026-12-31/README.md](../verify/authwall-inventory-2026-12-31/README.md) —
AUTHWALL-1 inventory validation, mutations, and the full regeneration delta
control on the corpus copy. AUTHWALL-2 proof is recorded in the task report in
`docs/tasks/AUTHWALL-2-classifier-scope-and-mark-guard.md`.
