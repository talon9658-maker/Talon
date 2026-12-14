CREATE TABLE anomaly_state (
    instrument_id INTEGER NOT NULL REFERENCES instrument(id),
    kind TEXT NOT NULL,
    last_at INTEGER NOT NULL,
    streak INTEGER NOT NULL,
    open_event INTEGER NOT NULL CHECK (open_event IN (0,1)),
    cooldown_until INTEGER NOT NULL,
    PRIMARY KEY (instrument_id,kind)
) STRICT, WITHOUT ROWID;

CREATE TABLE anomaly_event (
    id INTEGER PRIMARY KEY,
    instrument_id INTEGER NOT NULL REFERENCES instrument(id),
    kind TEXT NOT NULL,
    phase TEXT NOT NULL CHECK (phase IN ('triggered','recovered')),
    observed_at INTEGER NOT NULL,
    available_at INTEGER NOT NULL,
    value REAL NOT NULL,
    baseline REAL NOT NULL,
    threshold REAL NOT NULL,
    rule_version INTEGER NOT NULL DEFAULT 1,
    UNIQUE (instrument_id,kind,phase,observed_at)
) STRICT;
