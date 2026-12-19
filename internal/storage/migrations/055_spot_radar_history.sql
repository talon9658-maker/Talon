CREATE TABLE spot_radar_history (
    instrument_id INTEGER NOT NULL REFERENCES instrument(id),
    hour_at INTEGER NOT NULL,
    sampled_at INTEGER NOT NULL,
    opportunity REAL,
    risk REAL,
    preview_opportunity REAL,
    preview_risk REAL,
    PRIMARY KEY (instrument_id, hour_at)
) STRICT;
