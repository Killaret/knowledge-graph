ALTER TABLE notes DROP CONSTRAINT IF EXISTS notes_content_status_check;
UPDATE notes SET content_status = NULL WHERE content_status = 'needs_review';
ALTER TABLE notes ADD CONSTRAINT notes_content_status_check
  CHECK (content_status IN ('unavailable'));
ALTER TABLE notes DROP COLUMN IF EXISTS is_imported;
