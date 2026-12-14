CREATE TABLE strategy_track_result (
    signal_id INTEGER NOT NULL,
    horizon_ms INTEGER NOT NULL,
    measured_at INTEGER NOT NULL,
    status TEXT NOT NULL CHECK(status IN ('covered','partial','missing')),
    start_price TEXT NOT NULL,
    end_price TEXT NOT NULL,
    return_ratio TEXT NOT NULL,
    mfe TEXT NOT NULL,
    mae TEXT NOT NULL,
    covered_bars INTEGER NOT NULL,
    expected_bars INTEGER NOT NULL,
    PRIMARY KEY(signal_id,horizon_ms),
    FOREIGN KEY(signal_id,horizon_ms) REFERENCES strategy_track(signal_id,horizon_ms)
) STRICT, WITHOUT ROWID;
