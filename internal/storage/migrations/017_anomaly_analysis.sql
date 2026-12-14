CREATE TABLE anomaly_analysis (
    event_id INTEGER PRIMARY KEY REFERENCES anomaly_event(id),
    checked_at INTEGER NOT NULL,
    trade_coverage INTEGER NOT NULL,
    trade_net TEXT NOT NULL,
    large_net TEXT NOT NULL,
    oi_quantity TEXT NOT NULL,
    funding_rate TEXT NOT NULL,
    depth_status TEXT NOT NULL DEFAULT 'UNAVAILABLE',
    depth_json TEXT NOT NULL DEFAULT ''
) STRICT;
