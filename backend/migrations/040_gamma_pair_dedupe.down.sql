-- Undo 040_gamma_pair_dedupe. Rows carry their original weight and direction,
-- so reviving the stamped rows restores the pre-repair state. Intended for
-- an immediate rollback; rows deleted later by a user do not carry the stamp.

UPDATE links
SET deleted_at = NULL,
    metadata = metadata - 'gamma_pair_dedupe'
WHERE metadata ? 'gamma_pair_dedupe';
