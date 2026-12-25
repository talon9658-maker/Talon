package storage

import (
	"context"
	"database/sql"
	"errors"
)

type SignalFeedback struct {
	Verdict   string `json:"verdict"`
	Note      string `json:"note"`
	UpdatedAt int64  `json:"updated_at"`
}

func (store *Store) StrategyFeedback(ctx context.Context, id int64) (SignalFeedback, error) {
	var feedback SignalFeedback
	err := store.db.QueryRowContext(ctx, `SELECT COALESCE(f.verdict,'unreviewed'),COALESCE(f.note,''),COALESCE(f.updated_at,0)
		FROM strategy_signal s LEFT JOIN strategy_feedback_history f ON f.signal_id=s.id
		WHERE s.id=? ORDER BY f.updated_at DESC,f.id DESC LIMIT 1`, id).Scan(&feedback.Verdict, &feedback.Note, &feedback.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return feedback, ErrNotFound
	}
	return feedback, err
}

func (store *Store) SaveStrategyFeedback(ctx context.Context, id int64, feedback SignalFeedback) error {
	var key int64
	err := store.db.QueryRowContext(ctx, `INSERT INTO strategy_feedback_history(signal_id,verdict,note,updated_at) SELECT id,?,?,? FROM strategy_signal WHERE id=?
		RETURNING signal_id`, feedback.Verdict, feedback.Note, feedback.UpdatedAt, id).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

type StrategyReview struct {
	RuleID         string   `json:"rule_id"`
	Name           string   `json:"name"`
	Version        int      `json:"version"`
	Mode           string   `json:"mode"`
	SampleGroup    string   `json:"sample_group"`
	Horizon        int64    `json:"horizon_ms"`
	Total          int      `json:"total"`
	Pending        int      `json:"pending"`
	DueUnmeasured  int      `json:"due_unmeasured"`
	Missing        int      `json:"missing"`
	Delisted       int      `json:"delisted"`
	Partial        int      `json:"partial"`
	Covered        int      `json:"covered"`
	Overlap        int      `json:"overlap"`
	FalsePositive  int      `json:"false_positive"`
	ReturnCount    int      `json:"return_count"`
	BenchmarkCount int      `json:"benchmark_count"`
	AvgReturn      *float64 `json:"average_return"`
	AvgExcess      *float64 `json:"average_excess"`
}

func (store *Store) StrategyReview(ctx context.Context, asOf int64) ([]StrategyReview, error) {
	return store.StrategyReviewByGroup(ctx, asOf, "")
}

func (store *Store) StrategyReviewByGroup(ctx context.Context, asOf int64, group string) ([]StrategyReview, error) {
	return store.strategyReviewByOrigin(ctx, asOf, group, false)
}

func (store *Store) StrategyBackfillReview(ctx context.Context, asOf int64, group string) ([]StrategyReview, error) {
	return store.strategyReviewByOrigin(ctx, asOf, group, true)
}

func (store *Store) strategyReviewByOrigin(ctx context.Context, asOf int64, group string, backfill bool) ([]StrategyReview, error) {
	outcomes := `SELECT signal_id,horizon_ms,status,return_ratio,excess_return,delisted_at FROM strategy_track_result
		WHERE measured_at<=?1 AND (settled_at IS NULL OR settled_at<=?1)`
	joinOutcome := " LEFT JOIN "
	if backfill {
		outcomes = `SELECT b.signal_id,b.horizon_ms,json_extract(b.result,'$.status') AS status,
			json_extract(b.result,'$.return_ratio') AS return_ratio,json_extract(b.result,'$.excess_return') AS excess_return,json_extract(b.result,'$.delisted_at') AS delisted_at
			FROM strategy_track_backfill b WHERE b.id=(SELECT x.id FROM strategy_track_backfill x
			WHERE (x.signal_id,x.horizon_ms)=(b.signal_id,b.horizon_ms) AND x.created_at<=?1
			ORDER BY x.created_at DESC,x.id DESC LIMIT 1)`
		joinOutcome = " JOIN "
	}
	rows, err := store.db.QueryContext(ctx, `WITH samples AS (
		SELECT r.id,r.name,s.version,s.mode,t.horizon_ms,t.due_at,s.cutoff_at,COALESCE(outcome.status,'pending') AS status,
			COALESCE(NULLIF(json_extract(v.definition,'$.sample_group'),''),'unclassified') AS sample_group,
			NULLIF(outcome.return_ratio,'') AS period_return,NULLIF(outcome.excess_return,'') AS excess,
			outcome.delisted_at,
			COALESCE((SELECT f.verdict FROM strategy_feedback_history f WHERE f.signal_id=s.id AND f.updated_at<=?1 ORDER BY f.updated_at DESC,f.id DESC LIMIT 1),'unreviewed') AS verdict,
			MAX(t.due_at) OVER (PARTITION BY r.id,s.version,s.mode,t.horizon_ms,s.instrument_id ORDER BY s.cutoff_at,s.id ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING) AS previous_due
		FROM strategy_track t JOIN strategy_signal s ON s.id=t.signal_id JOIN strategy_rule r ON r.id=s.rule_id
		JOIN strategy_version v ON (v.rule_id,v.version)=(s.rule_id,s.version)
		`+joinOutcome+`(`+outcomes+`) outcome ON (outcome.signal_id,outcome.horizon_ms)=(t.signal_id,t.horizon_ms)
		WHERE s.evaluated_at<=?1
	), grouped AS (SELECT *,previous_due IS NOT NULL AND previous_due>cutoff_at AS overlapping_window FROM samples)
	SELECT id,name,version,mode,sample_group,horizon_ms,COUNT(*),
		COUNT(CASE WHEN status='pending' AND due_at>?1 THEN 1 END),COUNT(CASE WHEN status='pending' AND due_at<=?1 THEN 1 END),
		COUNT(CASE WHEN status='missing' THEN 1 END),COUNT(delisted_at),COUNT(CASE WHEN status='partial' THEN 1 END),COUNT(CASE WHEN status='covered' THEN 1 END),
		COUNT(CASE WHEN overlapping_window THEN 1 END),COUNT(CASE WHEN verdict='false_positive' THEN 1 END),COUNT(CASE WHEN NOT overlapping_window THEN period_return END),COUNT(CASE WHEN NOT overlapping_window THEN excess END),
		AVG(CASE WHEN NOT overlapping_window THEN CAST(period_return AS DOUBLE PRECISION) END),AVG(CASE WHEN NOT overlapping_window THEN CAST(excess AS DOUBLE PRECISION) END)
		FROM grouped WHERE (?2='' OR sample_group=?2) GROUP BY id,name,version,mode,sample_group,horizon_ms
		ORDER BY id DESC,version DESC,mode,horizon_ms LIMIT 300`, asOf, group)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]StrategyReview, 0)
	for rows.Next() {
		var row StrategyReview
		if err := rows.Scan(&row.RuleID, &row.Name, &row.Version, &row.Mode, &row.SampleGroup, &row.Horizon, &row.Total, &row.Pending, &row.DueUnmeasured, &row.Missing, &row.Delisted, &row.Partial, &row.Covered, &row.Overlap, &row.FalsePositive, &row.ReturnCount, &row.BenchmarkCount, &row.AvgReturn, &row.AvgExcess); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}
