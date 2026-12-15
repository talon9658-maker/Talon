CREATE TABLE strategy_feedback_history (
    id INTEGER PRIMARY KEY,
    signal_id INTEGER NOT NULL REFERENCES strategy_signal(id),
    updated_at INTEGER NOT NULL,
    verdict TEXT NOT NULL CHECK(verdict IN ('unreviewed','useful','false_positive')),
    note TEXT NOT NULL
) STRICT;

CREATE INDEX strategy_feedback_by_signal ON strategy_feedback_history(signal_id,updated_at DESC,id DESC);

INSERT INTO strategy_feedback_history(signal_id,updated_at,verdict,note)
SELECT signal_id,updated_at,verdict,note FROM strategy_feedback;

DROP TABLE strategy_feedback;

ALTER TABLE strategy_track_result ADD COLUMN settled_at INTEGER CHECK(settled_at>0);
