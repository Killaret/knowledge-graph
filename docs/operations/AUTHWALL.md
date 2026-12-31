# AUTHWALL-1 — content-unavailable status: operations

Scope of 1.0: inventory, durable machine-readable status, exclusion from
gamma/automatic links. Capture-time detection, recapture and UI indication are
post-1.0 — see `docs/tasks/AUTHWALL-1-login-wall-stub-notes.md`.

## What the status is

`notes.content_status` (migration 042), NULL for normal notes, the single 1.0
value `unavailable` for notes whose capture holds no usable content — login-wall
stubs, empty or meta-only extractions. Server-owned: read-only in the API
(`GET /notes/{id}` exposes it), never accepted from clients, preserved through
ordinary editing because the repository round-trips it through the domain
entity. API contract detail: `docs/api/API_EN.md` section «Content status».

## What it does

- The embedding worker purges the stale embedding of a flagged note and skips
  the NLP call; no gamma generation follows.
- Every embedding-repository query excludes flagged notes with one predicate
  (`IS DISTINCT FROM 'unavailable'`) — corpus enumeration, recompute scan and
  both sides of the similarity joins. The invariant holds even while a stale
  embedding row exists; in steady state flagged notes carry no embeddings at
  all.
- Full regeneration (`cmd/gamma-links-regenerate`) therefore rebuilds the
  automatic graph without them. Manual links are never touched.

## The classifier

Single implementation in `backend/internal/application/contentstatus`, reused
by the inventory, the marking tool and the acceptance fixtures. Import-shaped
notes only (manual notes are structurally outside): canonical
`quality.LooksLikeAuthwall`, the owner annotation «за авторизацией», empty
body after the import first-line, or a body thinner than 200 runes (the
refetch stub threshold). Borderline import notes (200–1000 runes, available)
are never auto-flagged — they are the owner-review list.

## Running the inventory

Against a COPY of the corpus (never the personal stack; restore procedure as
in [docs/verify/authwall-inventory-2026-12-31/README.md](../verify/authwall-inventory-2026-12-31/README.md)):

```bash
cd backend
go run ./cmd/authwall-inventory \
  --dsn "postgresql://…copy…" \
  --rows /local/outside/git/rows.jsonl \
  --report ./report.md
```

Read-only. The rows artifact carries ids and metrics, no title/content —
local only, never Git. The report is aggregates and belongs in Git. Re-run on
the same copy must print the same reproducibility hash (acceptance 1).

## Marking

```bash
go run ./cmd/authwall-mark \
  --dsn "postgresql://…copy…" \
  --expect-hash <hash from the reviewed inventory> [--dry-run]
```

The tool re-classifies the live corpus and **refuses to write** unless it
reproduces `--expect-hash` exactly — the marking is bound to the reviewed
inventory. One transaction: `content_status='unavailable'` on flagged notes +
delete their `note_embeddings` rows. Nothing else is written. Then run the
ordinary full regeneration (`cmd/gamma-links-regenerate`) to rebuild the
automatic graph without the flagged notes.

## Evidence

[docs/verify/authwall-inventory-2026-12-31/README.md](../verify/authwall-inventory-2026-12-31/README.md) — inventory validation,
mutations, and the full regeneration delta control on the corpus copy.
