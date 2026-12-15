ALTER TABLE bar_compaction ADD COLUMN source_interval_ms INTEGER NOT NULL DEFAULT 60000 CHECK(source_interval_ms > 0);
ALTER TABLE bar_compaction ADD COLUMN target_interval_ms INTEGER NOT NULL DEFAULT 300000 CHECK(target_interval_ms > source_interval_ms AND target_interval_ms % source_interval_ms = 0);

CREATE INDEX bar_partition_retention ON bar_partition(interval_ms,id,to_at);
CREATE INDEX bar_compaction_source_interval ON bar_compaction(source_interval_ms);
