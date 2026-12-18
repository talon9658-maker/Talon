ALTER TABLE strategy_alert ADD COLUMN severity INTEGER NOT NULL DEFAULT 2 CHECK(severity IN (1,2));
ALTER TABLE strategy_alert ADD COLUMN upgraded_at INTEGER;

ALTER TABLE strategy_alert_action_history RENAME TO strategy_alert_action_history_old;
CREATE TABLE strategy_alert_action_history (
    id INTEGER PRIMARY KEY,
    alert_id INTEGER NOT NULL REFERENCES strategy_alert(id),
    action TEXT NOT NULL CHECK(action IN ('ack','ignore','resolve','mute','escalate')),
    revision INTEGER NOT NULL CHECK(revision>=0),
    occurred_at INTEGER,
    until INTEGER
) STRICT;
INSERT INTO strategy_alert_action_history(id,alert_id,action,revision,occurred_at,until)
SELECT id,alert_id,action,revision,occurred_at,until FROM strategy_alert_action_history_old;
DROP TABLE strategy_alert_action_history_old;
CREATE INDEX strategy_alert_action_history_page ON strategy_alert_action_history(alert_id,id);

CREATE TABLE strategy_signal_escalation (
    signal_id INTEGER PRIMARY KEY REFERENCES strategy_signal(id),
    cutoff_at INTEGER NOT NULL,
    evaluated_at INTEGER NOT NULL,
    evidence TEXT NOT NULL
) STRICT;

ALTER TABLE strategy_outbox RENAME TO strategy_outbox_old;
CREATE TABLE strategy_outbox (
    id INTEGER PRIMARY KEY,
    signal_id INTEGER NOT NULL REFERENCES strategy_signal(id),
    channel TEXT NOT NULL CHECK(channel='station'),
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    delivered_at INTEGER,
    suppressed_at INTEGER,
    severity INTEGER NOT NULL DEFAULT 2 CHECK(severity IN (1,2)),
    UNIQUE(signal_id,channel,severity)
) STRICT;
INSERT INTO strategy_outbox(id,signal_id,channel,created_at,expires_at,delivered_at,suppressed_at)
SELECT id,signal_id,channel,created_at,expires_at,delivered_at,suppressed_at FROM strategy_outbox_old;
DROP TABLE strategy_outbox_old;
CREATE INDEX strategy_outbox_pending ON strategy_outbox(delivered_at,expires_at);
CREATE INDEX strategy_outbox_pending_expiry ON strategy_outbox(expires_at)
    WHERE delivered_at IS NULL AND suppressed_at IS NULL;

ALTER TABLE strategy_external RENAME TO strategy_external_old;
CREATE TABLE strategy_external (
    id INTEGER PRIMARY KEY,
    signal_id INTEGER NOT NULL REFERENCES strategy_signal(id),
    channel TEXT NOT NULL CHECK(channel IN ('feishu','webhook')),
    profile TEXT NOT NULL,
    status TEXT NOT NULL CHECK(status IN ('pending','sending','delivered','expired','failed','uncertain','muted','unconfigured')),
    attempts INTEGER NOT NULL DEFAULT 0,
    next_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    last_status TEXT NOT NULL DEFAULT '',
    retry_suppressed INTEGER NOT NULL DEFAULT 0 CHECK(retry_suppressed IN (0,1)),
    severity INTEGER NOT NULL DEFAULT 2 CHECK(severity IN (1,2)),
    UNIQUE(signal_id,channel,profile,severity)
) STRICT;
INSERT INTO strategy_external(id,signal_id,channel,profile,status,attempts,next_at,expires_at,last_status,retry_suppressed)
SELECT id,signal_id,channel,profile,status,attempts,next_at,expires_at,last_status,retry_suppressed FROM strategy_external_old;
DROP TABLE strategy_external_old;
CREATE INDEX strategy_external_due ON strategy_external(status,next_at);
CREATE INDEX strategy_external_pending_expiry ON strategy_external(expires_at) WHERE status='pending';
