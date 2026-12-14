CREATE TABLE bar_revision (
    instrument_id INTEGER NOT NULL REFERENCES instrument(id),
    interval_ms INTEGER NOT NULL,
    open_at INTEGER NOT NULL,
    available_at INTEGER NOT NULL,
    open_value TEXT NOT NULL,
    high_value TEXT NOT NULL,
    low_value TEXT NOT NULL,
    close_value TEXT NOT NULL,
    base_volume TEXT NOT NULL,
    quote_volume TEXT NOT NULL,
    PRIMARY KEY (instrument_id, interval_ms, open_at, available_at)
) STRICT, WITHOUT ROWID;

INSERT INTO bar_revision
SELECT instrument_id,interval_ms,open_at,available_at,open_value,high_value,low_value,close_value,base_volume,quote_volume
FROM bar_stage WHERE closed=1;

CREATE TRIGGER bar_revision_on_insert AFTER INSERT ON bar_stage WHEN NEW.closed=1
BEGIN
    INSERT INTO bar_revision VALUES (NEW.instrument_id,NEW.interval_ms,NEW.open_at,NEW.available_at,
        NEW.open_value,NEW.high_value,NEW.low_value,NEW.close_value,NEW.base_volume,NEW.quote_volume);
END;

CREATE TRIGGER bar_revision_on_update AFTER UPDATE ON bar_stage WHEN NEW.closed=1
BEGIN
    INSERT INTO bar_revision VALUES (NEW.instrument_id,NEW.interval_ms,NEW.open_at,NEW.available_at,
        NEW.open_value,NEW.high_value,NEW.low_value,NEW.close_value,NEW.base_volume,NEW.quote_volume);
END;
