-- AUTHWALL-1: durable machine-readable content status (spec: docs/tasks/AUTHWALL-1-login-wall-stub-notes.md).
--
-- Separate real column, not a metadata key: PUT /notes replaces the metadata
-- object wholesale, so a key there would not survive ordinary editing — the
-- spec demands the opposite. The status is server-owned evidence: written by
-- the inventory marking and (post-1.0) the capture pipeline, never accepted
-- from note create/update requests, preserved verbatim through edits because
-- the repository round-trips it through the domain entity.
--
-- NULL means a normal note — no status row noise for the 99% case.
-- Vocabulary is deliberately minimal in 1.0; the CHECK is the extension point.
ALTER TABLE notes ADD COLUMN content_status TEXT CHECK (content_status IN ('unavailable'));

-- The gamma exclusion and the inventory report filter by this flag; a partial
-- index keeps that cheap without indexing the all-NULL majority.
CREATE INDEX idx_notes_content_status ON notes(content_status) WHERE content_status IS NOT NULL;
