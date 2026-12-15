CREATE TABLE anomaly_station_alert (
    id INTEGER PRIMARY KEY,
    episode_id INTEGER NOT NULL REFERENCES anomaly_episode(id) ON DELETE CASCADE,
    trigger_event_id INTEGER NOT NULL REFERENCES anomaly_event(id) ON DELETE CASCADE,
    severity INTEGER NOT NULL CHECK(severity IN (1,2)),
    observed_at INTEGER NOT NULL,
    available_at INTEGER NOT NULL,
    value REAL NOT NULL,
    baseline REAL NOT NULL,
    threshold REAL NOT NULL,
    acknowledged_at INTEGER,
    UNIQUE(episode_id,severity)
) STRICT;
