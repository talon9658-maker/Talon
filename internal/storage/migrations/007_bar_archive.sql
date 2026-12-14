CREATE TABLE bar_partition (
    id INTEGER PRIMARY KEY,
    interval_ms INTEGER NOT NULL,
    from_at INTEGER NOT NULL,
    to_at INTEGER NOT NULL CHECK(to_at > from_at),
    path TEXT NOT NULL UNIQUE,
    sha256 TEXT NOT NULL,
    rows INTEGER NOT NULL CHECK(rows > 0),
    bytes INTEGER NOT NULL CHECK(bytes > 0),
    schema_version INTEGER NOT NULL,
    published_at INTEGER NOT NULL
) STRICT;

CREATE TABLE bar_partition_instrument (
    partition_id INTEGER NOT NULL REFERENCES bar_partition(id),
    instrument_id INTEGER NOT NULL REFERENCES instrument(id),
    PRIMARY KEY(instrument_id, partition_id)
) STRICT, WITHOUT ROWID;

CREATE INDEX bar_revision_archive_idx ON bar_revision(open_at,interval_ms);
