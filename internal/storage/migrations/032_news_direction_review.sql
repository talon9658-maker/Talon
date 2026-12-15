CREATE TABLE news_direction_review (
    id INTEGER PRIMARY KEY,
    article_id INTEGER NOT NULL REFERENCES news_article(id),
    direction TEXT NOT NULL CHECK(direction IN ('positive','negative','neutral','unknown')),
    note TEXT NOT NULL CHECK(length(note) BETWEEN 1 AND 480),
    reviewed_at INTEGER NOT NULL
) STRICT;

CREATE INDEX news_direction_review_revision ON news_direction_review(article_id,reviewed_at,id);
CREATE INDEX news_article_publication_window ON news_article(published_at,available_at);
