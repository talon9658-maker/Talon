CREATE TABLE asset_logo (
    asset_id INTEGER PRIMARY KEY REFERENCES asset(id),
    source TEXT NOT NULL DEFAULT '',
    source_url TEXT NOT NULL DEFAULT '',
    local_path TEXT NOT NULL DEFAULT '',
    sha256 TEXT NOT NULL DEFAULT '' CHECK (sha256='' OR (length(sha256)=64 AND sha256 NOT GLOB '*[^0-9a-f]*')),
    status TEXT NOT NULL CHECK (status IN ('ready','retry')),
    updated_at INTEGER NOT NULL DEFAULT 0,
    next_retry_at INTEGER NOT NULL
) STRICT;
