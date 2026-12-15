ALTER TABLE strategy_alert ADD COLUMN ignored_at INTEGER;
ALTER TABLE strategy_alert ADD COLUMN resolved_at INTEGER;
ALTER TABLE strategy_alert ADD COLUMN muted_until INTEGER;
ALTER TABLE strategy_alert ADD COLUMN revision INTEGER NOT NULL DEFAULT 0 CHECK(revision>=0);
