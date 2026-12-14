ALTER TABLE strategy_rule ADD COLUMN muted_until INTEGER NOT NULL DEFAULT 0;
ALTER TABLE strategy_outbox ADD COLUMN suppressed_at INTEGER;
