CREATE TABLE venue (
    id INTEGER PRIMARY KEY,
    code TEXT NOT NULL UNIQUE
) STRICT;

CREATE TABLE asset (
    id INTEGER PRIMARY KEY,
    asset_key TEXT NOT NULL UNIQUE,
    ticker TEXT NOT NULL
) STRICT;

CREATE TABLE instrument (
    id INTEGER PRIMARY KEY,
    venue_id INTEGER NOT NULL REFERENCES venue(id),
    asset_id INTEGER NOT NULL REFERENCES asset(id),
    kind TEXT NOT NULL CHECK (kind IN ('SPOT','USDT_PERP')),
    symbol TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('PENDING','TRADING','HALTED','DELISTING','DELISTED','UNKNOWN')),
    first_seen_at INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    UNIQUE (venue_id, kind, symbol)
) STRICT;

CREATE TABLE instrument_rule (
    instrument_id INTEGER NOT NULL REFERENCES instrument(id),
    version INTEGER NOT NULL CHECK (version > 0),
    tick TEXT NOT NULL,
    step TEXT NOT NULL,
    multiplier TEXT NOT NULL,
    effective_at INTEGER NOT NULL,
    PRIMARY KEY (instrument_id, version)
) STRICT, WITHOUT ROWID;

CREATE TABLE watch (
    asset_id INTEGER PRIMARY KEY REFERENCES asset(id),
    watched INTEGER NOT NULL CHECK (watched IN (0,1)),
    revision INTEGER NOT NULL CHECK (revision > 0),
    updated_at INTEGER NOT NULL
) STRICT;

CREATE TABLE catalog_watermark (
    venue_id INTEGER NOT NULL REFERENCES venue(id),
    kind TEXT NOT NULL CHECK (kind IN ('SPOT','USDT_PERP')),
    refreshed_at INTEGER NOT NULL,
    PRIMARY KEY (venue_id, kind)
) STRICT, WITHOUT ROWID;

CREATE INDEX instrument_asset_idx ON instrument(asset_id);
