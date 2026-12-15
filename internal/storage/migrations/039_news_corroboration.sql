CREATE TABLE news_corroboration_review (
    id INTEGER PRIMARY KEY,
    article_id INTEGER NOT NULL REFERENCES news_article(id),
    compared_article_id INTEGER NOT NULL REFERENCES news_article(id),
    verdict TEXT NOT NULL CHECK(verdict IN ('independent','syndicated','conflict','unknown')),
    note TEXT NOT NULL CHECK(length(note) BETWEEN 1 AND 480),
    reviewed_at INTEGER NOT NULL CHECK(reviewed_at>0),
    CHECK(article_id<>compared_article_id)
) STRICT;

CREATE INDEX news_corroboration_revision ON news_corroboration_review(article_id,reviewed_at,id);
