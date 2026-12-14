CREATE TABLE news_coverage (
    source TEXT NOT NULL,
    started_at INTEGER NOT NULL,
    sampled_at INTEGER NOT NULL,
    healthy INTEGER NOT NULL CHECK(healthy IN (0,1)),
    PRIMARY KEY(source,sampled_at)
) STRICT, WITHOUT ROWID;
