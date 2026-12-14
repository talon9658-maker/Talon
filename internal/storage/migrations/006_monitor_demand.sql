CREATE TABLE monitor_demand (
    asset_id INTEGER NOT NULL REFERENCES asset(id),
    source TEXT NOT NULL CHECK (source IN ('manual','anomaly','calendar','strategy')),
    level INTEGER NOT NULL CHECK (level BETWEEN 2 AND 4),
    requested_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL CHECK (expires_at = 0 OR expires_at > requested_at),
    PRIMARY KEY (asset_id,source)
) STRICT, WITHOUT ROWID;
