CREATE TABLE sector_assignment (
    asset_id INTEGER PRIMARY KEY REFERENCES asset(id),
    revision INTEGER NOT NULL CHECK(revision>0),
    updated_at INTEGER NOT NULL CHECK(updated_at>0)
) STRICT;

CREATE TABLE sector_member (
    asset_id INTEGER NOT NULL REFERENCES asset(id),
    sector_code TEXT NOT NULL CHECK(length(sector_code) BETWEEN 1 AND 32),
    valid_from_at INTEGER NOT NULL CHECK(valid_from_at>0),
    valid_to_at INTEGER CHECK(valid_to_at>valid_from_at),
    source TEXT NOT NULL DEFAULT 'manual' CHECK(source='manual'),
    PRIMARY KEY (asset_id,sector_code,valid_from_at)
) STRICT, WITHOUT ROWID;

CREATE UNIQUE INDEX sector_member_open ON sector_member(asset_id,sector_code) WHERE valid_to_at IS NULL;

CREATE TABLE sector_breadth_report (
    window_at INTEGER NOT NULL,
    sector_code TEXT NOT NULL,
    direction TEXT NOT NULL CHECK(direction IN ('up','down')),
    sample TEXT NOT NULL CHECK(json_valid(sample)),
    PRIMARY KEY(window_at,sector_code,direction)
) STRICT, WITHOUT ROWID;
