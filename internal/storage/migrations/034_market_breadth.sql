CREATE TABLE market_breadth_latest (
    singleton INTEGER PRIMARY KEY CHECK(singleton=1),
    observed_at INTEGER NOT NULL,
    sample TEXT NOT NULL CHECK(json_valid(sample))
) STRICT;

CREATE TABLE market_breadth_report (
    window_at INTEGER NOT NULL,
    direction TEXT NOT NULL CHECK(direction IN ('up','down')),
    sample TEXT NOT NULL CHECK(json_valid(sample)),
    PRIMARY KEY(window_at,direction)
) STRICT, WITHOUT ROWID;

CREATE INDEX anomaly_market_trigger_recent ON anomaly_event(observed_at,instrument_id,kind)
    WHERE phase='triggered' AND kind IN ('scan_price_up','scan_price_down');
