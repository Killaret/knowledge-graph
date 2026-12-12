-- LINK-PAIR-1: one live automatic gamma/related edge per unordered note pair.
--
-- Generation used to see only outgoing rows, so legacy data can contain both
-- A -> B and B -> A for one unordered pair. Keep exactly one live row per
-- pair. Survivor selection is deterministic and repeatable: highest weight
-- first, then the smallest UUID id as a stable tie-breaker. The direction of
-- an already stored survivor is left unchanged; newly generated rows use the
-- canonical smaller-UUID -> larger-UUID direction.
--
-- Losing rows are soft-deleted and stamped rather than suppressed: this is a
-- data repair of machine-generated duplicates, not a human rejection. Manual
-- (source_type='user') rows, rows of other types and link_suppressions are
-- untouched.

DO $$
DECLARE
    deduped_count int;
BEGIN
    WITH ranked AS (
        SELECT id,
               ROW_NUMBER() OVER (
                   PARTITION BY LEAST(source_note_id, target_note_id),
                                GREATEST(source_note_id, target_note_id)
                   ORDER BY weight DESC, id
               ) AS rn
        FROM links
        WHERE link_type = 'related'
          AND source_type = 'gamma'
          AND deleted_at IS NULL
    )
    UPDATE links AS l
    SET deleted_at = now(),
        metadata = COALESCE(l.metadata, '{}'::jsonb)
            || jsonb_build_object('gamma_pair_dedupe', jsonb_build_object(
                   'migration', '040_gamma_pair_dedupe',
                   'reason', 'duplicate automatic related row on unordered pair'))
    FROM ranked
    WHERE l.id = ranked.id
      AND ranked.rn > 1;

    GET DIAGNOSTICS deduped_count = ROW_COUNT;
    RAISE NOTICE 'gamma pair dedupe: % duplicate rows soft-deleted', deduped_count;
END $$;
