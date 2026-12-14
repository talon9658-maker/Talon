CREATE TABLE position_ratio (
    instrument_id INTEGER NOT NULL REFERENCES instrument(id),
    kind TEXT NOT NULL CHECK(kind IN ('top_account','top_position','global_account')),
    observed_at INTEGER NOT NULL,
    available_at INTEGER NOT NULL,
    value TEXT NOT NULL,
    PRIMARY KEY(instrument_id,kind,observed_at)
) STRICT, WITHOUT ROWID;
