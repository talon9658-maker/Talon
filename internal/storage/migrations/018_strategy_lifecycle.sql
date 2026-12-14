CREATE TABLE strategy_rule (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL,
    state TEXT NOT NULL CHECK(state IN ('draft','observation','enabled','paused')),
    revision INTEGER NOT NULL CHECK(revision>0),
    version INTEGER NOT NULL CHECK(version>0),
    changed_at INTEGER NOT NULL,
    FOREIGN KEY(id,version) REFERENCES strategy_version(rule_id,version) DEFERRABLE INITIALLY DEFERRED
) STRICT;

CREATE TABLE strategy_version (
    rule_id INTEGER NOT NULL REFERENCES strategy_rule(id),
    version INTEGER NOT NULL,
    definition TEXT NOT NULL,
    sha256 TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY(rule_id,version)
) STRICT, WITHOUT ROWID;

CREATE TABLE strategy_progress (
    rule_id INTEGER NOT NULL,
    version INTEGER NOT NULL,
    instrument_id INTEGER NOT NULL REFERENCES instrument(id),
    activation INTEGER NOT NULL,
    cutoff_at INTEGER NOT NULL,
    streak INTEGER NOT NULL,
    open_signal INTEGER,
    cooldown_until INTEGER NOT NULL,
    PRIMARY KEY(rule_id,version,instrument_id,activation),
    FOREIGN KEY(rule_id,version) REFERENCES strategy_version(rule_id,version)
) STRICT, WITHOUT ROWID;

CREATE TABLE strategy_signal (
    id INTEGER PRIMARY KEY,
    rule_id INTEGER NOT NULL,
    version INTEGER NOT NULL,
    instrument_id INTEGER NOT NULL REFERENCES instrument(id),
    cutoff_at INTEGER NOT NULL,
    evaluated_at INTEGER NOT NULL,
    mode TEXT NOT NULL CHECK(mode IN ('strict','observation')),
    evidence TEXT NOT NULL,
    recovered_at INTEGER,
    FOREIGN KEY(rule_id,version) REFERENCES strategy_version(rule_id,version),
    UNIQUE(rule_id,version,instrument_id,cutoff_at,mode)
) STRICT;

CREATE TABLE strategy_outbox (
    id INTEGER PRIMARY KEY,
    signal_id INTEGER NOT NULL REFERENCES strategy_signal(id),
    channel TEXT NOT NULL CHECK(channel='station'),
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    delivered_at INTEGER,
    UNIQUE(signal_id,channel)
) STRICT;

CREATE TABLE strategy_alert (
    id INTEGER PRIMARY KEY,
    signal_id INTEGER NOT NULL UNIQUE REFERENCES strategy_signal(id),
    created_at INTEGER NOT NULL,
    acknowledged_at INTEGER
) STRICT;

CREATE TABLE strategy_track (
    signal_id INTEGER NOT NULL REFERENCES strategy_signal(id),
    horizon_ms INTEGER NOT NULL,
    due_at INTEGER NOT NULL,
    PRIMARY KEY(signal_id,horizon_ms)
) STRICT, WITHOUT ROWID;

CREATE INDEX strategy_outbox_pending ON strategy_outbox(delivered_at,expires_at);
CREATE INDEX strategy_track_due ON strategy_track(due_at);
