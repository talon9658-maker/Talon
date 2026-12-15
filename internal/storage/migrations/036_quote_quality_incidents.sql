CREATE TABLE quote_quality_incident (
    id INTEGER PRIMARY KEY,
    market TEXT NOT NULL CHECK(market IN ('SPOT','USDT_PERP')),
    component TEXT NOT NULL CHECK(component IN ('catalog','stream')),
    state TEXT NOT NULL CHECK(state IN ('offline','restricted','rate_limited','stale')),
    http_status INTEGER NOT NULL CHECK(http_status=0 OR http_status BETWEEN 400 AND 599),
    started_at INTEGER NOT NULL CHECK(started_at>0),
    ended_at INTEGER CHECK(ended_at>=started_at),
    end_state TEXT NOT NULL DEFAULT '' CHECK(end_state IN ('','recovered','changed')),
    CHECK((ended_at IS NULL)=(end_state=''))
) STRICT;

CREATE UNIQUE INDEX quote_quality_open ON quote_quality_incident(market,component) WHERE ended_at IS NULL;
CREATE INDEX quote_quality_per_source ON quote_quality_incident(market,component,id);
