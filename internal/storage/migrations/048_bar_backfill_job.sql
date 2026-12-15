CREATE TABLE bar_backfill_job (
    id INTEGER PRIMARY KEY,
    request_key TEXT NOT NULL UNIQUE,
    instrument_id INTEGER NOT NULL REFERENCES instrument(id),
    interval TEXT NOT NULL CHECK(interval IN ('1m','5m','15m','1h','4h','1d')),
    from_at INTEGER NOT NULL,
    to_at INTEGER NOT NULL CHECK(to_at>from_at),
    next_at INTEGER NOT NULL CHECK(next_at>=from_at AND next_at<=to_at),
    state TEXT NOT NULL CHECK(state IN ('queued','running','completed','partial','failed','canceled')),
    missing_bars INTEGER NOT NULL DEFAULT 0 CHECK(missing_bars>=0),
    failure_count INTEGER NOT NULL DEFAULT 0 CHECK(failure_count>=0),
    retry_at INTEGER NOT NULL DEFAULT 0,
    error_code TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE INDEX bar_backfill_job_ready ON bar_backfill_job(retry_at,id) WHERE state='queued';

CREATE TABLE bar_backfill_source_retry (
    kind TEXT PRIMARY KEY CHECK(kind IN ('SPOT','USDT_PERP')),
    retry_at INTEGER NOT NULL
) STRICT, WITHOUT ROWID;
