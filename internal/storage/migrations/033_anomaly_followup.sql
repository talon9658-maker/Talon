CREATE TABLE anomaly_followup (
    event_id INTEGER PRIMARY KEY REFERENCES anomaly_event(id),
    seal_at INTEGER NOT NULL,
    sample TEXT CHECK(sample IS NULL OR (length(sample)<=8192 AND json_valid(sample)))
) STRICT;

CREATE INDEX anomaly_followup_due ON anomaly_followup(seal_at,event_id) WHERE sample IS NULL;
CREATE INDEX anomaly_followup_age ON anomaly_followup(seal_at,event_id);
