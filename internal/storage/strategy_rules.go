package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"talon/internal/strategy"
	"time"
)

type StrategyRule struct {
	ID         string        `json:"id"`
	Name       string        `json:"name"`
	State      string        `json:"state"`
	Revision   int           `json:"revision"`
	Version    int           `json:"version"`
	ChangedAt  int64         `json:"changed_at"`
	MutedUntil int64         `json:"muted_until"`
	Digest     string        `json:"sha256"`
	Tree       strategy.Tree `json:"tree"`
}

const ruleSelect = `SELECT r.id,r.name,r.state,r.revision,r.version,r.changed_at,r.muted_until,v.sha256,v.definition
	FROM strategy_rule r JOIN strategy_version v ON v.rule_id=r.id AND v.version=r.version`

func scanRule(row rowScanner) (StrategyRule, error) {
	var rule StrategyRule
	var raw string
	err := row.Scan(&rule.ID, &rule.Name, &rule.State, &rule.Revision, &rule.Version, &rule.ChangedAt, &rule.MutedUntil, &rule.Digest, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return rule, ErrNotFound
	}
	if err != nil {
		return rule, err
	}
	return rule, json.Unmarshal([]byte(raw), &rule.Tree)
}

func (store *Store) SetStrategyMute(ctx context.Context, id, until int64) error {
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		var updated int64
		err := tx.QueryRowContext(ctx, `UPDATE strategy_rule SET muted_until=? WHERE id=? RETURNING id`, until, id).Scan(&updated)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		now := time.Now().UnixMilli()
		if err != nil || until <= now {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE strategy_outbox SET suppressed_at=? WHERE delivered_at IS NULL AND suppressed_at IS NULL AND expires_at>=? AND signal_id IN (SELECT id FROM strategy_signal WHERE rule_id=?)`, now, now, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE strategy_external SET status='muted',last_status='strategy_muted' WHERE status='pending' AND expires_at>? AND signal_id IN (SELECT id FROM strategy_signal WHERE rule_id=?)`, now, id); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE strategy_external SET retry_suppressed=1,last_status='strategy_muted' WHERE status='sending' AND retry_suppressed=0 AND signal_id IN (SELECT id FROM strategy_signal WHERE rule_id=?)`, id)
		return err
	})
}

func (store *Store) StrategyRules(ctx context.Context, active bool) ([]StrategyRule, error) {
	query := ruleSelect
	if active {
		query += ` WHERE r.state IN ('observation','enabled')`
	}
	rows, err := store.db.QueryContext(ctx, query+` ORDER BY r.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]StrategyRule, 0)
	for rows.Next() {
		rule, err := scanRule(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, rule)
	}
	return result, rows.Err()
}

type StrategyVersion struct {
	Version   int           `json:"version"`
	Tree      strategy.Tree `json:"tree"`
	Digest    string        `json:"sha256"`
	CreatedAt int64         `json:"created_at"`
}

func (store *Store) StrategyVersions(ctx context.Context, id int64) ([]StrategyVersion, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT version,definition,sha256,created_at FROM strategy_version WHERE rule_id=? ORDER BY version DESC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]StrategyVersion, 0)
	for rows.Next() {
		var v StrategyVersion
		var raw string
		if err := rows.Scan(&v.Version, &raw, &v.Digest, &v.CreatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &v.Tree); err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}

func (store *Store) StrategyVersion(ctx context.Context, id int64, version int) (StrategyVersion, error) {
	var result StrategyVersion
	var raw string
	err := store.db.QueryRowContext(ctx, `SELECT version,definition,sha256,created_at FROM strategy_version WHERE rule_id=? AND version=?`, id, version).
		Scan(&result.Version, &raw, &result.Digest, &result.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return result, ErrNotFound
	}
	if err != nil {
		return result, err
	}
	return result, json.Unmarshal([]byte(raw), &result.Tree)
}

type RuleChange struct {
	Name            string
	Tree            *strategy.Tree
	State           string
	Revision        int
	Restore         int
	ExpectedVersion int
}

func ValidRuleName(name string) bool { return strings.TrimSpace(name) != "" && len(name) <= 180 }

func addStrategyVersion(ctx context.Context, tx *sql.Tx, id int64, version int, tree strategy.Tree, now int64) error {
	body, err := json.Marshal(tree)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(body)
	_, err = tx.ExecContext(ctx, `INSERT INTO strategy_version VALUES(?,?,?,?,?)`, id, version, string(body), hex.EncodeToString(digest[:]), now)
	return err
}

func insertStrategyDraft(ctx context.Context, tx *sql.Tx, name string, tree strategy.Tree, now int64) (int64, error) {
	var id int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO strategy_rule(name,state,revision,version,changed_at) VALUES(?,'draft',1,1,?) RETURNING id`, strings.TrimSpace(name), now).Scan(&id); err != nil {
		return 0, err
	}
	return id, addStrategyVersion(ctx, tx, id, 1, tree, now)
}

func (store *Store) ChangeStrategy(ctx context.Context, id int64, change RuleChange, now int64) (StrategyRule, error) {
	var result StrategyRule
	err := transact(ctx, store.db, func(tx *sql.Tx) error {
		if id == 0 {
			if change.Tree == nil || change.State != "" || change.Revision != 0 || change.Restore != 0 || change.ExpectedVersion != 0 || !ValidRuleName(change.Name) {
				return errors.New("invalid strategy creation")
			}
			if err := strategy.Validate(*change.Tree); err != nil {
				return err
			}
			var err error
			id, err = insertStrategyDraft(ctx, tx, change.Name, *change.Tree, now)
			if err != nil {
				return err
			}
		} else {
			current, err := scanRule(tx.QueryRowContext(ctx, ruleSelect+` WHERE r.id=?`, id))
			if err != nil {
				return err
			}
			if current.Revision != change.Revision || change.ExpectedVersion != 0 && current.Version != change.ExpectedVersion {
				return ErrConflict
			}
			name, state, version := current.Name, current.State, current.Version
			if change.Name != "" {
				if !ValidRuleName(change.Name) {
					return errors.New("invalid strategy name")
				}
				name = strings.TrimSpace(change.Name)
			}
			if change.Restore != 0 {
				var raw string
				err := tx.QueryRowContext(ctx, `SELECT definition FROM strategy_version WHERE rule_id=? AND version=?`, id, change.Restore).Scan(&raw)
				if errors.Is(err, sql.ErrNoRows) {
					return ErrNotFound
				}
				if err != nil {
					return err
				}
				var tree strategy.Tree
				if err := json.Unmarshal([]byte(raw), &tree); err != nil {
					return err
				}
				change.Tree = &tree
			}
			if change.Tree != nil {
				tree := *change.Tree
				if change.Restore == 0 && tree.SampleGroup == "" {
					tree.SampleGroup = current.Tree.SampleGroup
				}
				if err := strategy.Validate(tree); err != nil {
					return err
				}
				version++
				state = "draft"
				if err := addStrategyVersion(ctx, tx, id, version, tree, now); err != nil {
					return err
				}
			} else if change.State != "" {
				state = change.State
			}
			if version == current.Version && name == current.Name && state == current.State {
				result = current
				return nil
			}
			_, err = tx.ExecContext(ctx, `UPDATE strategy_rule SET name=?,state=?,version=?,revision=revision+1,changed_at=? WHERE id=?`, name, state, version, now, id)
			if err != nil {
				return err
			}
		}
		var err error
		result, err = scanRule(tx.QueryRowContext(ctx, ruleSelect+` WHERE r.id=?`, id))
		return err
	})
	return result, err
}
