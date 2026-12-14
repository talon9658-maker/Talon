CREATE TABLE trade_minute (
    instrument_id INTEGER NOT NULL REFERENCES instrument(id),
    open_at INTEGER NOT NULL,
    available_at INTEGER NOT NULL,
    status TEXT NOT NULL CHECK(status IN ('OK','GAP')),
    payload TEXT NOT NULL,
    PRIMARY KEY(instrument_id, open_at)
) STRICT, WITHOUT ROWID;
