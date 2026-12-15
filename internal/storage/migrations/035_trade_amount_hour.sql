CREATE TABLE trade_amount_hour (
    instrument_id INTEGER NOT NULL REFERENCES instrument(id),
    open_at INTEGER NOT NULL CHECK(open_at > 0 AND open_at % 3600000 = 0),
    available_at INTEGER NOT NULL CHECK(available_at >= open_at + 3600000),
    formula_version INTEGER NOT NULL CHECK(formula_version > 0),
    histogram TEXT NOT NULL CHECK(length(histogram) <= 262144 AND json_valid(histogram)),
    PRIMARY KEY(instrument_id,open_at,formula_version)
) STRICT, WITHOUT ROWID;

CREATE INDEX trade_amount_hour_retention ON trade_amount_hour(open_at);
