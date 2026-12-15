CREATE TABLE strategy_track_backfill (
    id INTEGER PRIMARY KEY,
    signal_id INTEGER NOT NULL,
    horizon_ms INTEGER NOT NULL,
    data_as_of INTEGER NOT NULL CHECK(data_as_of>0),
    created_at INTEGER NOT NULL CHECK(created_at>=data_as_of),
    result TEXT NOT NULL CHECK(json_valid(result)),
    UNIQUE(signal_id,horizon_ms,data_as_of),
    FOREIGN KEY(signal_id,horizon_ms) REFERENCES strategy_track(signal_id,horizon_ms) ON DELETE CASCADE
) STRICT;

CREATE INDEX strategy_track_backfill_latest ON strategy_track_backfill(signal_id,horizon_ms,created_at DESC,id DESC);
