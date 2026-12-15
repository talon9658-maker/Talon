CREATE TABLE news_alert_next (
    event_id INTEGER PRIMARY KEY REFERENCES news_event(id),
    article_id INTEGER NOT NULL REFERENCES news_article(id),
    importance INTEGER NOT NULL CHECK(importance BETWEEN 70 AND 100),
    emitted_at INTEGER NOT NULL,
    rule_key TEXT NOT NULL CHECK(rule_key IN ('S022','news.important'))
) STRICT;

INSERT INTO news_alert_next SELECT n.event_id,n.article_id,n.importance,n.emitted_at,
    CASE WHEN a.source='fed' AND e.category='macro' OR a.source='sec' AND e.category='regulation' THEN 'S022' ELSE 'news.important' END
FROM news_alert n JOIN news_article a ON a.id=n.article_id JOIN news_event e ON e.id=n.event_id;

DROP TABLE news_alert;
ALTER TABLE news_alert_next RENAME TO news_alert;

CREATE INDEX news_alert_recent ON news_alert(emitted_at DESC,event_id DESC);
CREATE INDEX news_policy_window ON news_alert(emitted_at DESC,event_id DESC) WHERE rule_key='S022';

CREATE TABLE news_monitor_request (
    event_id INTEGER NOT NULL REFERENCES news_alert(event_id),
    asset_id INTEGER NOT NULL REFERENCES asset(id),
    requested_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL CHECK(expires_at>requested_at),
    PRIMARY KEY(event_id,asset_id)
) STRICT, WITHOUT ROWID;

CREATE INDEX news_monitor_active ON news_monitor_request(expires_at,asset_id);
