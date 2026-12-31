DROP INDEX IF EXISTS idx_notes_content_status;
ALTER TABLE notes DROP COLUMN IF EXISTS content_status;
