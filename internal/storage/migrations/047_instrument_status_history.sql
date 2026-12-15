CREATE TABLE instrument_status_history (
    instrument_id INTEGER NOT NULL REFERENCES instrument(id),
    observed_at INTEGER NOT NULL,
    status TEXT NOT NULL CHECK(status IN ('PENDING','TRADING','HALTED','DELISTING','DELISTED','UNKNOWN')),
    PRIMARY KEY(instrument_id,observed_at)
) STRICT, WITHOUT ROWID;

INSERT INTO instrument_status_history(instrument_id,observed_at,status)
SELECT i.id,CASE WHEN i.status='UNKNOWN' THEN COALESCE(w.refreshed_at,i.last_seen_at) ELSE i.last_seen_at END,i.status
FROM instrument i LEFT JOIN catalog_watermark w ON (w.venue_id,w.kind)=(i.venue_id,i.kind);

CREATE TRIGGER instrument_status_on_insert AFTER INSERT ON instrument
BEGIN
    INSERT INTO instrument_status_history VALUES(NEW.id,NEW.last_seen_at,NEW.status);
END;

CREATE TRIGGER instrument_status_on_change AFTER UPDATE OF status ON instrument
WHEN OLD.status<>NEW.status
BEGIN
    INSERT INTO instrument_status_history
    VALUES(NEW.id,CASE WHEN NEW.status='UNKNOWN' THEN COALESCE((SELECT refreshed_at FROM catalog_watermark
        WHERE (venue_id,kind)=(NEW.venue_id,NEW.kind)),NEW.last_seen_at) ELSE NEW.last_seen_at END,NEW.status);
END;

ALTER TABLE strategy_track_result ADD COLUMN delisted_at INTEGER CHECK(delisted_at>0);
