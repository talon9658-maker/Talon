ALTER TABLE strategy_track ADD COLUMN lease_until INTEGER NOT NULL DEFAULT 0 CHECK(lease_until>=0);
