CREATE TABLE storage_usage_sample (
    sample_hour INTEGER PRIMARY KEY,
    sampled_at INTEGER NOT NULL,
    total_bytes INTEGER NOT NULL CHECK(total_bytes >= 0)
) STRICT;
