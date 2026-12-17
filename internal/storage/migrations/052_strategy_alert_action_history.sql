CREATE TABLE strategy_alert_action_history (
    id INTEGER PRIMARY KEY,
    alert_id INTEGER NOT NULL REFERENCES strategy_alert(id),
    action TEXT NOT NULL CHECK(action IN ('ack','ignore','resolve','mute')),
    revision INTEGER NOT NULL CHECK(revision>=0),
    occurred_at INTEGER,
    until INTEGER
) STRICT;

INSERT INTO strategy_alert_action_history(alert_id,action,revision,occurred_at,until)
SELECT id,'ack',revision,acknowledged_at,NULL FROM strategy_alert WHERE acknowledged_at IS NOT NULL
UNION ALL
SELECT id,'ignore',revision,ignored_at,NULL FROM strategy_alert WHERE ignored_at IS NOT NULL
UNION ALL
SELECT id,'resolve',revision,resolved_at,NULL FROM strategy_alert WHERE resolved_at IS NOT NULL
UNION ALL
SELECT id,'mute',revision,NULL,muted_until FROM strategy_alert WHERE muted_until IS NOT NULL;

CREATE INDEX strategy_alert_action_history_page ON strategy_alert_action_history(alert_id,id);
