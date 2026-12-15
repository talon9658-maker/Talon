CREATE TABLE open_interest_history (
    instrument_id INTEGER NOT NULL REFERENCES instrument(id),
    observed_at INTEGER NOT NULL CHECK(observed_at>0 AND observed_at%900000=0),
    available_at INTEGER NOT NULL CHECK(available_at>=observed_at),
    quantity TEXT NOT NULL,
    PRIMARY KEY(instrument_id,observed_at,available_at)
) STRICT, WITHOUT ROWID;
