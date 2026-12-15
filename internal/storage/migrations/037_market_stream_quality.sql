ALTER TABLE quote_quality_incident RENAME TO quote_quality_incident_legacy;

CREATE TABLE quote_quality_incident (
    id INTEGER PRIMARY KEY,
    market TEXT NOT NULL CHECK(market IN ('SPOT','USDT_PERP')),
    component TEXT NOT NULL CHECK(component IN ('catalog','stream','trades','depth')),
    symbol TEXT NOT NULL DEFAULT '' CHECK(length(symbol)<=64),
    state TEXT NOT NULL CHECK(state IN ('offline','restricted','rate_limited','stale','gap','processing')),
    http_status INTEGER NOT NULL CHECK(http_status=0 OR http_status BETWEEN 400 AND 599),
    started_at INTEGER NOT NULL CHECK(started_at>0),
    ended_at INTEGER CHECK(ended_at>=started_at),
    end_state TEXT NOT NULL DEFAULT '' CHECK(end_state IN ('','recovered','changed','unsubscribed')),
    CHECK((component='depth' AND symbol<>'') OR component='trades' OR symbol=''),
    CHECK((ended_at IS NULL)=(end_state=''))
) STRICT;

INSERT INTO quote_quality_incident (id,market,component,state,http_status,started_at,ended_at,end_state)
SELECT id,market,component,state,http_status,started_at,ended_at,end_state FROM quote_quality_incident_legacy;

DROP TABLE quote_quality_incident_legacy;

CREATE UNIQUE INDEX quote_quality_open ON quote_quality_incident(market,component,symbol) WHERE ended_at IS NULL;
CREATE INDEX quote_quality_per_source ON quote_quality_incident(market,component,symbol,id);
CREATE INDEX quote_quality_closed ON quote_quality_incident(ended_at) WHERE ended_at IS NOT NULL;
