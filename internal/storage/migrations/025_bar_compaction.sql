CREATE TABLE bar_compaction (
    old_path TEXT NOT NULL UNIQUE,
    old_sha256 TEXT NOT NULL,
    old_bytes INTEGER NOT NULL CHECK(old_bytes > 0),
    replacement_fine TEXT NOT NULL,
    replacement_coarse TEXT NOT NULL,
    from_at INTEGER NOT NULL,
    to_at INTEGER NOT NULL CHECK(to_at > from_at),
    removed_rows INTEGER NOT NULL CHECK(removed_rows > 0),
    preserved_rows INTEGER NOT NULL CHECK(preserved_rows >= 0),
    added_rows INTEGER NOT NULL CHECK(added_rows >= 0),
    saved_bytes INTEGER NOT NULL CHECK(saved_bytes > 0),
    completed_at INTEGER NOT NULL,
    unlinked INTEGER NOT NULL DEFAULT 0 CHECK(unlinked IN (0,1))
) STRICT;

CREATE INDEX bar_compaction_pending ON bar_compaction(unlinked) WHERE unlinked=0;
CREATE INDEX strategy_signal_cutoff ON strategy_signal(cutoff_at);
