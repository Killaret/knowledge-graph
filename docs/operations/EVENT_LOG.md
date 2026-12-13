# System Decision Journal — event_log (VERIFY-LOG-1)

Operational documentation for the durable core of the VERIFY-LOG-1 system journal.
Normative event catalog: [`../verify/decision-inventory.md`](../verify/decision-inventory.md).
Envelope schema: [`scripts/verify/event-schema.json`](../../scripts/verify/event-schema.json).

## What lives where

- **stdout is the authoritative full stream.** Every decision event of every level is rendered
  there as a JSON line in the VERIFY-LOG-1 envelope.
- **`event_log` is a searchable replica of the durable subset only.** Rows are the events marked
  `durable=yes` in the decision inventory: security/data mutations (`auth.login.*`,
  `auth.token.rejected`, `note.access.denied`, `note.create/update/delete/restore.accepted`) and
  operational failures (`queue.note_task.enqueue_failed`, `worker.task.failed`, and — once the
  stage-B emitters land — `worker.embedding.failed`, `nlp.embed.failed`, `nlp.model.unready`,
  `worker.autosync.failed`). High-frequency success events stay stdout-only by design, so the
  table never becomes a second queue.

## Writer architecture

Both backend and worker attach an asynchronous writer (`systemlog.EventLogWriter`) to the
decision-event logger:

- Enqueue is non-blocking. A full buffer (1024 events) drops events and counts them — durable
  logging must never stall an HTTP request or a worker handler.
- Inserts run on the writer's own background context: the request context dies with the response
  and must not cancel storage.
- One retry per event after 250 ms; a still-failing insert is dropped, counted in `failed` and
  logged to stderr as an ordinary operational line. stdout still carries the event, so nothing
  becomes invisible — but the durable copy is lost, which is why the counters matter.
- Graceful shutdown drains the buffer before the database pool closes (10 s budget).

The table itself is created by backend migration `041_create_event_log`. The worker does not run
migrations: on a fresh stack the backend applies them at startup, and until then the worker's
inserts surface as counted operational errors — never as worker failures.

## Reading the journal

Minimal read access is the `eventlog` CLI (read-only, never modifies rows):

```powershell
cd backend
go run ./cmd/eventlog --limit 20
go run ./cmd/eventlog --event auth.login.failed --since 24h
go run ./cmd/eventlog --request-id <correlation-id> --service worker
```

The DSN comes from `DATABASE_URL` or `-dsn`. Against the test stack from the host:

```powershell
go run ./cmd/eventlog -dsn "postgres://test:test@127.0.0.1:15434/knowledge_test?sslmode=disable" --limit 5
```

(adjust credentials to the stack's `.env`). Rows print as JSON lines, newest first;
`recorded_at` is the insert time and can lag `ts` (the emission time) because the writer is
asynchronous.

Direct SQL works too — the proof query for durable events is a plain read-only `SELECT`:

```sql
SELECT ts, level, service, event, request_id, data
FROM event_log
ORDER BY ts DESC
LIMIT 20;
```

## Retention

Rows older than **`EVENT_LOG_RETENTION_DAYS`** (default `30`) are purged by the writer at startup
and then every 24 hours. Both backend and worker run the purge; the `DELETE` is idempotent, so
the duplication is harmless. Setting the variable to `0` disables the purge — the table then
grows unbounded and becomes the operator's responsibility.

## Operational signals

The writer exposes counters (`Stats()`): `inserted`, `dropped`, `failed`, `purged`. They are not
yet exported over HTTP — the first visible symptoms of trouble are stderr lines:

- `[eventlog] WARNING: durable event dropped, buffer full` — emission burst exceeded the buffer;
  the table is missing events stdout has.
- `[eventlog] WARNING: durable event ... dropped after retry` — PostgreSQL insert failing;
  usually a missing table (migrations not applied yet) or a degraded connection.
- `[eventlog] WARNING: retention purge failed` — purge could not run; table growth continues.

## Data policy

Only the sanitized copy of `data` ever reaches the table — the same payload stdout rendered:
identifiers, counts, stable classes, durations. Secrets, tokens, cookies, note titles/content,
payload text and raw error strings are redacted before storage; non-finite floats are redacted
because `encoding/json` cannot marshal them. `ts` is the emission time of the decision and may
differ by microseconds from the stdout line's `ts` — correlation joins use `request_id`, event
names and entity ids, never exact timestamps.
