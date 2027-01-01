-- P11-4 slice 3: user cluster renames. Names are user data, not cache — they
-- live in PostgreSQL so they survive Redis flushes and container rebuilds.
-- The row is keyed by visibility scope because partitions (and therefore
-- cluster ids) are computed per scope; a rename applies exactly where the
-- user saw the cluster. Inheritance of cluster ids across recomputation is
-- what carries the rename forward.
CREATE TABLE cluster_names (
    scope      TEXT NOT NULL,
    cluster_id TEXT NOT NULL,
    name       TEXT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (scope, cluster_id)
);
