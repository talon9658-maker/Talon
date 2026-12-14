ALTER TABLE strategy_track_result ADD COLUMN benchmark_return TEXT NOT NULL DEFAULT '';
ALTER TABLE strategy_track_result ADD COLUMN excess_return TEXT NOT NULL DEFAULT '';

CREATE TABLE strategy_feedback (
    signal_id INTEGER PRIMARY KEY REFERENCES strategy_signal(id),
    verdict TEXT NOT NULL CHECK(verdict IN ('unreviewed','useful','false_positive')),
    note TEXT NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;
