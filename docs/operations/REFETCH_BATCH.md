# REFETCH-1 batch refetch driver

`cmd/refetch-batch` is the operator driver for mass re-fetching legacy URL notes. It is deliberately split into two commands: a read-only preview and an explicit apply. The driver never edits notes directly with SQL; HTTP refetch and batch refetch share `internal/application/refetch`, so both use the same stage-A extraction, title selection, `previous_content` backup, domain validation and repository save path.

## Safety contract

- **Preview is read-only.** It reads PostgreSQL, fetches source pages and calls NLP `/normalize` only to prove that derivatives can be computed. It does not save notes, Mongo artifacts, queue tasks or embeddings.
- **Reports are private.** `-out` must be an absolute path to an empty directory outside the repository. `report.html` contains full current and proposed note text. `manifest.json` contains hashes, titles and operational metadata but intentionally omits full note bodies.
- **Only `ready` rows can be applied.** Skips are explicit: missing note, missing `source_url`, fetch failure, empty/stub extraction, suspected authwall, invalid extraction, unchanged content or NLP validation failure.
- **Apply is bound to the reviewed version.** The owner copies `manifest_hash` into `-confirm-manifest-hash`. Before each write the driver reloads the note, compares the current database hash with the preview baseline, fetches the source again and compares the fresh proposed hash with the reviewed hash. Any mismatch skips that note.
- **Existing restore points are not overwritten.** A note that already has `metadata.previous_content` is skipped; restore or consciously clear that restore point first.
- **No hidden per-note cascade.** Batch apply does not enqueue the usual four update tasks inside every save. After the selected writes, `-enqueue-derivatives` performs one explicit operator action: `extract-keywords` plus `nlp:normalize` for each applied note. The normalize worker then re-embeds from the fresh artifact and the normal worker chain refreshes links/recommendations.
- **Mass apply requires a fresh Personal backup** under the normal Personal-data rule, even though the driver writes through repositories rather than deleting data.

There is still a narrow database race between the baseline check and repository save because notes do not carry an optimistic-lock version. Do not edit selected notes while apply is running; a later owner edit makes the next run skip through `baseline_mismatch`.

## Preview

Example for the already running Personal stack. The output directory must be new or empty:

```powershell
cd backend
$env:DATABASE_URL = "postgresql://personal:<password>@127.0.0.1:5433/knowledge_personal?sslmode=disable"
$env:REDIS_URL = "127.0.0.1:16380"
$env:NLP_SERVICE_URL = "http://127.0.0.1:5001"
$env:JWT_SECRET = "local-cli-only"
go run ./cmd/refetch-batch `
  -mode preview `
  -inventory-md D:/kg-refetch-personal/inventory-2026-12-13.md `
  -section "Кандидаты только на preview" `
  -out D:/kg-refetch-personal/preview-YYYYMMDD `
  -nlp-url http://127.0.0.1:5001
```

Use `-ids-file` instead of `-inventory-md` for an explicit plain UUID list. Inventory parsing reads UUIDs only from the named `##` section and accepts the dated inventory count suffix (`— 57` or `(57)`), so skip sections are not accidentally included.

Outputs:

- `manifest.json` — machine manifest and `manifest_hash`;
- `report.html` — owner-facing side-by-side comparison for every `ready` row plus skip reasons for all rows.

Review `report.html` outside the repository. A green automatic status is not approval: the owner still chooses the exact versions.

Known deployment caveat (2026-12-20): preview validates against the **running** NLP service. If that container was started without `NLP_MAX_TEXT_LENGTH=20000`, `/normalize` still rejects text over 10 000 characters and long candidates land in `nlp_validation_failed` even though the compose default is already correct. Recreate the NLP container and re-run preview for those rows; do not truncate text to fit the stale limit.

## Apply after owner confirmation

Use a new empty output directory. Copy the hash printed by preview:

```powershell
go run ./cmd/refetch-batch `
  -mode apply `
  -manifest D:/kg-refetch-personal/preview-YYYYMMDD/manifest.json `
  -confirm-manifest-hash <manifest_hash> `
  -out D:/kg-refetch-personal/apply-YYYYMMDD `
  -nlp-url http://127.0.0.1:5001 `
  -enqueue-derivatives
```

Add `-apply-ids <file>` to apply only an owner-selected UUID subset. Rows not in `ready` are never selected. The apply report records `applied`, `baseline_mismatch`, `source_changed`, `previous_content_exists` and ordinary preview failures per note.

After workers finish, verify the derivative chain rather than trusting enqueue success:

1. Note content/title hash in PostgreSQL is the applied hash.
2. `note_keywords` rows exist for each applied note.
3. Mongo `nlp_artifacts` current `source_hash` matches the applied title/content hash.
4. `note_embeddings` for the active model were updated after the artifact.
5. Link/recommendation refresh tasks completed or were explicitly re-run.

The exact SQL/Mongo queries depend on the stack; use read-only `SELECT`/find operations only.
