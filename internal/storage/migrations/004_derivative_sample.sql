CREATE TABLE derivative_sample (
    instrument_id INTEGER NOT NULL REFERENCES instrument(id),
    observed_at INTEGER NOT NULL CHECK (observed_at > 0),
    available_at INTEGER NOT NULL CHECK (available_at >= observed_at),
    open_interest TEXT NOT NULL,
    funding_rate TEXT NOT NULL,
    funding_observed_at INTEGER NOT NULL,
    next_funding_at INTEGER NOT NULL,
    PRIMARY KEY (instrument_id, observed_at)
) STRICT, WITHOUT ROWID;
