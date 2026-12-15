package storage

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"talon/internal/news"
)

const newsMonitorLimit = 8
const newsAssetsPerAlert = 3
const newsMonitorTTL = 2 * time.Hour

func registerNewsAlert(ctx context.Context, tx *sql.Tx, event, articleID int64, source news.Source, article news.Article) error {
	stamp := source.CheckedAt
	assessment := news.Assess(source.Key, source.Category, article.Title, article.PublishedAt, stamp)
	if assessment.Credibility < 90 || article.PublishedAt <= 0 || article.PublishedAt > stamp || stamp-article.PublishedAt > time.Hour.Milliseconds() {
		return nil
	}
	assets, err := explicitNewsAssets(ctx, tx, news.ExplicitPairs(article.Title))
	if err != nil {
		return err
	}
	if assessment.Scope == "unknown" && len(assets) > 0 {
		assessment = news.AssessWithAssetMatch(source.Key, source.Category, article.Title, article.PublishedAt, stamp, true)
	}
	key, threshold := "news.important", 75
	if news.OfficialPolicy(source.Key, source.Category) {
		key, threshold = "S022", 70
	}
	if assessment.Importance == nil || *assessment.Importance < threshold {
		return nil
	}
	var inserted int64
	err = tx.QueryRowContext(ctx, `INSERT INTO news_alert(event_id,article_id,importance,emitted_at,rule_key) VALUES(?,?,?,?,?)
		ON CONFLICT DO NOTHING RETURNING event_id`, event, articleID, *assessment.Importance, stamp, key).Scan(&inserted)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil || len(assets) == 0 {
		return err
	}
	return requestNewsMonitoring(ctx, tx, event, stamp, assets)
}

func explicitNewsAssets(ctx context.Context, tx *sql.Tx, symbols []string) ([]int64, error) {
	if len(symbols) == 0 {
		return nil, nil
	}
	args := make([]any, 0, len(symbols))
	for _, symbol := range symbols {
		args = append(args, symbol)
	}
	places := strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT i.asset_id FROM instrument i JOIN venue v ON v.id=i.venue_id
		WHERE v.code='binance' AND i.status='TRADING' AND i.symbol IN (`+places+`) ORDER BY i.asset_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []int64
	for rows.Next() {
		var asset int64
		if err := rows.Scan(&asset); err != nil {
			return nil, err
		}
		result = append(result, asset)
	}
	return result, rows.Err()
}

func requestNewsMonitoring(ctx context.Context, tx *sql.Tx, event, stamp int64, assets []int64) error {
	var active int
	if err := tx.QueryRowContext(ctx, `SELECT count(DISTINCT asset_id) FROM news_monitor_request WHERE expires_at>?`, stamp).Scan(&active); err != nil {
		return err
	}
	remaining := min(newsMonitorLimit-active, newsAssetsPerAlert)
	for _, asset := range assets {
		if remaining <= 0 {
			break
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO news_monitor_request SELECT ?1,?2,?3,?4
			WHERE NOT EXISTS(SELECT 1 FROM monitor_demand WHERE asset_id=?2 AND source='manual')
			AND NOT EXISTS(SELECT 1 FROM news_monitor_request WHERE asset_id=?2 AND expires_at>?3)`, event, asset, stamp, stamp+newsMonitorTTL.Milliseconds())
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		remaining -= int(changed)
	}
	return nil
}
