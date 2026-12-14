CREATE TABLE news_alert (
    event_id INTEGER PRIMARY KEY REFERENCES news_event(id),
    article_id INTEGER NOT NULL REFERENCES news_article(id),
    importance INTEGER NOT NULL CHECK(importance BETWEEN 75 AND 100),
    emitted_at INTEGER NOT NULL
) STRICT;
