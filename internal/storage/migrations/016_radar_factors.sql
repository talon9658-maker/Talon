CREATE TABLE radar_stat (
    asset_id INTEGER NOT NULL REFERENCES asset(id),
    metric TEXT NOT NULL CHECK(metric IN ('bid_drop','funding_abs','oi_change')),
    hour_at INTEGER NOT NULL,
    available_at INTEGER NOT NULL,
    value REAL NOT NULL,
    PRIMARY KEY(asset_id,metric,hour_at)
) STRICT, WITHOUT ROWID;
