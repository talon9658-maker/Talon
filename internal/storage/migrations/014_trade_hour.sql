CREATE TABLE trade_hour (
    instrument_id INTEGER NOT NULL REFERENCES instrument(id),
    open_at INTEGER NOT NULL,
    available_at INTEGER NOT NULL,
    large_net REAL,
    width REAL,
    PRIMARY KEY(instrument_id,open_at)
) STRICT, WITHOUT ROWID;
