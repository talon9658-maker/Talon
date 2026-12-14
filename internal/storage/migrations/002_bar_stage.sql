CREATE TABLE bar_stage (
    instrument_id INTEGER NOT NULL REFERENCES instrument(id),
    interval_ms INTEGER NOT NULL CHECK (interval_ms > 0),
    open_at INTEGER NOT NULL CHECK (open_at > 0 AND open_at % interval_ms = 0),
    open_value TEXT NOT NULL,
    high_value TEXT NOT NULL,
    low_value TEXT NOT NULL,
    close_value TEXT NOT NULL,
    base_volume TEXT NOT NULL,
    quote_volume TEXT NOT NULL,
    closed INTEGER NOT NULL CHECK (closed IN (0,1)),
    available_at INTEGER NOT NULL CHECK (available_at >= open_at),
    PRIMARY KEY (instrument_id, interval_ms, open_at)
) STRICT, WITHOUT ROWID;
