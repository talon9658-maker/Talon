CREATE TABLE market_ingestion_setting (
    kind TEXT PRIMARY KEY CHECK(kind IN ('SPOT','USDT_PERP')),
    enabled INTEGER NOT NULL CHECK(enabled IN (0,1))
) STRICT, WITHOUT ROWID;

CREATE TABLE trade_replay_job (
    id INTEGER PRIMARY KEY,
    instrument_id INTEGER NOT NULL REFERENCES instrument(id),
    from_at INTEGER NOT NULL,
    to_at INTEGER NOT NULL CHECK(to_at>from_at),
    next_at INTEGER NOT NULL CHECK(next_at>=from_at AND next_at<=to_at),
    state TEXT NOT NULL CHECK(state IN ('queued','running','completed','partial','failed','canceled')),
    phase TEXT NOT NULL DEFAULT '',
    missing_hours INTEGER NOT NULL DEFAULT 0,
    flow_hours INTEGER NOT NULL DEFAULT 0,
    profile_hours INTEGER NOT NULL DEFAULT 0,
    failure_count INTEGER NOT NULL DEFAULT 0,
    retry_at INTEGER NOT NULL DEFAULT 0,
    error_code TEXT NOT NULL DEFAULT '',
    carry TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;
CREATE UNIQUE INDEX trade_replay_active ON trade_replay_job(instrument_id) WHERE state IN ('queued','running');

CREATE TABLE trade_replay_hour (
    instrument_id INTEGER NOT NULL REFERENCES instrument(id),
    open_at INTEGER NOT NULL,
    large_net REAL,
    large_available_at INTEGER,
    width REAL,
    profile_available_at INTEGER,
    poc REAL,
    bin_width TEXT NOT NULL,
    PRIMARY KEY(instrument_id,open_at)
) STRICT, WITHOUT ROWID;
