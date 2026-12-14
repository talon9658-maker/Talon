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
    UNIQUE(signal_id, channel, profile)
) STRICT;

CREATE INDEX strategy_external_due ON strategy_external(status,next_at);
