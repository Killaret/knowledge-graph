-- AUTHWALL-2: explicit import provenance and the reviewable-import status.
--
-- is_imported is provenance, not a content-shape inference: new manual CRUD
-- rows keep the default false even when the user stores metadata.source_url,
-- while every import pipeline sets true at creation time.
ALTER TABLE notes ADD COLUMN is_imported BOOLEAN NOT NULL DEFAULT false;

-- Legacy rows predate the provenance column, so their origin cannot be known
-- exactly. Recover the obvious historical imports once at migration time:
-- metadata.source_url or the canonical first-line import heading. This is a
-- one-time backfill for existing data; runtime classification must not use
-- these shape signals as provenance.
UPDATE notes
SET is_imported = true
WHERE COALESCE(metadata->>'source_url', '') <> ''
   OR content ~ '^##[[:space:]]+\[.*\]\(https?://';

-- PostgreSQL names the inline CHECK from migration 042 notes_content_status_check.
-- Extend the vocabulary: needs_review is a short imported capture awaiting the
-- user's explicit decision; unavailable remains direct evidence or rejection.
ALTER TABLE notes DROP CONSTRAINT IF EXISTS notes_content_status_check;
ALTER TABLE notes ADD CONSTRAINT notes_content_status_check
  CHECK (content_status IN ('unavailable', 'needs_review'));
