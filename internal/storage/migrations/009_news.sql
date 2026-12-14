CREATE TABLE news_source (
    key TEXT PRIMARY KEY,
    etag TEXT NOT NULL,
    last_modified TEXT NOT NULL,
    status TEXT NOT NULL,
    checked_at INTEGER NOT NULL,
    success_at INTEGER NOT NULL,
    next_at INTEGER NOT NULL,
    error TEXT NOT NULL
) STRICT, WITHOUT ROWID;

CREATE TABLE news_event (
    id INTEGER PRIMARY KEY,
    category TEXT NOT NULL,
    first_available_at INTEGER NOT NULL
) STRICT;

CREATE TABLE news_article (
    id INTEGER PRIMARY KEY,
    event_id INTEGER NOT NULL REFERENCES news_event(id),
    source TEXT NOT NULL,
    external_id TEXT NOT NULL,
    title TEXT NOT NULL,
    normalized_title TEXT NOT NULL,
    url TEXT NOT NULL,
    published_at INTEGER NOT NULL,
    available_at INTEGER NOT NULL,
    UNIQUE(source,external_id,available_at)
) STRICT;

CREATE INDEX news_title_time ON news_article(normalized_title,published_at);
CREATE INDEX news_article_url ON news_article(url);
CREATE INDEX news_members ON news_article(event_id,available_at);
