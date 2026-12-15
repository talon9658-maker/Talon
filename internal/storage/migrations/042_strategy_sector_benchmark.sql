CREATE TABLE strategy_sector_snapshot (
    signal_id INTEGER PRIMARY KEY REFERENCES strategy_signal(id) ON DELETE CASCADE,
    members TEXT NOT NULL CHECK(json_valid(members))
) STRICT;

ALTER TABLE strategy_track_result ADD COLUMN sector_benchmark TEXT CHECK(sector_benchmark IS NULL OR json_valid(sector_benchmark));

CREATE INDEX sector_member_code_time ON sector_member(sector_code,valid_from_at,valid_to_at,asset_id);
