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
		FROM strategy_signal s LEFT JOIN strategy_feedback f ON f.signal_id=s.id WHERE s.id=?`, id).Scan(&feedback.Verdict, &feedback.Note, &feedback.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return feedback, ErrNotFound
	}
	return feedback, err
}

func (store *Store) SaveStrategyFeedback(ctx context.Context, id int64, feedback SignalFeedback) error {
	var key int64
	err := store.db.QueryRowContext(ctx, `INSERT INTO strategy_feedback(signal_id,verdict,note,updated_at) SELECT id,?,?,? FROM strategy_signal WHERE id=?
		ON CONFLICT(signal_id) DO UPDATE SET verdict=excluded.verdict,note=excluded.note,updated_at=excluded.updated_at RETURNING signal_id`, feedback.Verdict, feedback.Note, feedback.UpdatedAt, id).Scan(&key)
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
	Horizon        int64    `json:"horizon_ms"`
	Total          int      `json:"total"`
	Pending        int      `json:"pending"`
	DueUnmeasured  int      `json:"due_unmeasured"`
	Missing        int      `json:"missing"`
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
	rows, err := store.db.QueryContext(ctx, `WITH samples AS (
		SELECT r.id,r.name,s.version,s.mode,t.horizon_ms,t.due_at,s.cutoff_at,COALESCE(outcome.status,'pending') AS status,
			NULLIF(outcome.return_ratio,'') AS period_return,NULLIF(outcome.excess_return,'') AS excess,
			COALESCE(f.verdict,'unreviewed') AS verdict,
			MAX(t.due_at) OVER (PARTITION BY r.id,s.version,s.mode,t.horizon_ms,s.instrument_id ORDER BY s.cutoff_at,s.id ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING) AS previous_due
		FROM strategy_track t JOIN strategy_signal s ON s.id=t.signal_id JOIN strategy_rule r ON r.id=s.rule_id
		LEFT JOIN strategy_track_result outcome ON (outcome.signal_id,outcome.horizon_ms)=(t.signal_id,t.horizon_ms) AND outcome.measured_at<=?
		LEFT JOIN strategy_feedback f ON f.signal_id=s.id AND f.updated_at<=? WHERE s.evaluated_at<=?
	), grouped AS (SELECT *,previous_due IS NOT NULL AND previous_due>cutoff_at AS overlaps FROM samples)
	SELECT id,name,version,mode,horizon_ms,COUNT(*),
		SUM(status='pending' AND due_at>?),SUM(status='pending' AND due_at<=?),SUM(status='missing'),SUM(status='partial'),SUM(status='covered'),
		SUM(overlaps),SUM(verdict='false_positive'),COUNT(CASE WHEN NOT overlaps THEN period_return END),COUNT(CASE WHEN NOT overlaps THEN excess END),
		AVG(CASE WHEN NOT overlaps THEN CAST(period_return AS REAL) END),AVG(CASE WHEN NOT overlaps THEN CAST(excess AS REAL) END) FROM grouped GROUP BY id,name,version,mode,horizon_ms
		ORDER BY id DESC,version DESC,mode,horizon_ms LIMIT 300`, asOf, asOf, asOf, asOf, asOf)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]StrategyReview, 0)
	for rows.Next() {
		var row StrategyReview
		if err := rows.Scan(&row.RuleID, &row.Name, &row.Version, &row.Mode, &row.Horizon, &row.Total, &row.Pending, &row.DueUnmeasured, &row.Missing, &row.Partial, &row.Covered, &row.Overlap, &row.FalsePositive, &row.ReturnCount, &row.BenchmarkCount, &row.AvgReturn, &row.AvgExcess); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}
