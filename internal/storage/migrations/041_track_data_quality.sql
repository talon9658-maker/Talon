ALTER TABLE strategy_track_result ADD COLUMN return_issue TEXT NOT NULL DEFAULT '' CHECK(return_issue IN ('','anchor_missing','endpoint_missing','both_missing','archive_unavailable'));
ALTER TABLE strategy_track_result ADD COLUMN path_issue TEXT NOT NULL DEFAULT '' CHECK(path_issue IN ('','anchor_missing','endpoint_missing','both_missing','no_full_minutes','minutes_missing','archive_unavailable'));
ALTER TABLE strategy_track_result ADD COLUMN benchmark_issue TEXT NOT NULL DEFAULT '' CHECK(benchmark_issue IN ('','target_return_missing','market_missing','anchor_missing','endpoint_missing','archive_unavailable'));

CREATE TABLE strategy_track_retry (
    signal_id INTEGER NOT NULL,
    horizon_ms INTEGER NOT NULL,
    attempts INTEGER NOT NULL CHECK(attempts BETWEEN 1 AND 16),
    retry_at INTEGER NOT NULL CHECK(retry_at>0),
    PRIMARY KEY(signal_id,horizon_ms),
    FOREIGN KEY(signal_id,horizon_ms) REFERENCES strategy_track(signal_id,horizon_ms) ON DELETE CASCADE
) STRICT, WITHOUT ROWID;
