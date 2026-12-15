CREATE TABLE notification_channel_state (
    channel TEXT PRIMARY KEY CHECK(channel IN ('feishu','webhook')),
    enabled INTEGER NOT NULL CHECK(enabled IN (0,1)),
    revision INTEGER NOT NULL CHECK(revision>=1),
    updated_at INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

ALTER TABLE strategy_external ADD COLUMN retry_suppressed INTEGER NOT NULL DEFAULT 0 CHECK(retry_suppressed IN (0,1));
