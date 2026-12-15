ALTER TABLE strategy_track_result ADD COLUMN path_version INTEGER NOT NULL DEFAULT 0 CHECK(path_version BETWEEN 0 AND 1);
ALTER TABLE strategy_track_result ADD COLUMN mfe_bar_open_at INTEGER;
ALTER TABLE strategy_track_result ADD COLUMN mae_bar_open_at INTEGER;
ALTER TABLE strategy_track_result ADD COLUMN reversal_at INTEGER;
ALTER TABLE strategy_track_result ADD COLUMN reversal_direction TEXT NOT NULL DEFAULT '' CHECK(reversal_direction IN ('','above','below'));

ALTER TABLE strategy_signal ADD COLUMN recovered_cutoff_at INTEGER;
ALTER TABLE strategy_signal ADD COLUMN recovery_evidence TEXT CHECK(recovery_evidence IS NULL OR json_valid(recovery_evidence));
