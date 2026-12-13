-- VERIFY-LOG-1 stage A: durable core of the system decision journal.
--
-- stdout stays the full observation stream; this table is a searchable replica
-- of the small durable=yes subset from docs/verify/decision-inventory.md
-- (security, data mutations, operational failures). It is written
-- asynchronously by the backend/worker event-log writer and must never sit in
-- the critical path of a request.
--
-- Columns mirror the envelope of scripts/verify/event-schema.json one to one.
-- `ts` is the emission time of the decision event; `created_at` is the insert
-- time of the durable row and can lag `ts` because the writer is asynchronous.
-- `data` stores the already sanitized payload: identifiers, counts, classes
-- and durations only — user content, secrets and raw error strings are
-- redacted before they ever reach this table.
--
-- Retention: rows older than EVENT_LOG_RETENTION_DAYS (default 30) are purged
-- by the writer; see docs/operations/EVENT_LOG.md.

CREATE TABLE IF NOT EXISTS event_log (
    id          BIGSERIAL    PRIMARY KEY,
    ts          TIMESTAMPTZ  NOT NULL,
    level       TEXT         NOT NULL,
    service     TEXT         NOT NULL,
    event       TEXT         NOT NULL,
    msg         TEXT         NOT NULL DEFAULT '',
    layer       TEXT         NOT NULL,
    request_id  TEXT         NOT NULL DEFAULT '',
    data        JSONB        NOT NULL DEFAULT '{}'::jsonb,
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT now()
);

-- Retrieval patterns of the verification harness and incident analysis:
-- newest first, one request across services, one event kind over time.
CREATE INDEX IF NOT EXISTS idx_event_log_ts         ON event_log (ts DESC);
CREATE INDEX IF NOT EXISTS idx_event_log_request_id ON event_log (request_id);
CREATE INDEX IF NOT EXISTS idx_event_log_event      ON event_log (event);
CREATE INDEX IF NOT EXISTS idx_event_log_service    ON event_log (service);
CREATE INDEX IF NOT EXISTS idx_event_log_level      ON event_log (level);
CREATE INDEX IF NOT EXISTS idx_event_log_layer      ON event_log (layer);
