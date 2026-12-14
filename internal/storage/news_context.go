package storage

import (
	"context"
	"database/sql"
	"errors"
	"talon/internal/news"
	"time"
)

type RelatedArticle struct {
	NewsArticle
	EventID    string          `json:"event_id"`
	Match      string          `json:"match"`
	Assessment news.Assessment `json:"assessment"`
}

type NewsWindow struct {
	Minutes  int              `json:"minutes"`
	State    string           `json:"state"`
	Articles []RelatedArticle `json:"articles"`
}

func (store *Store) NewsContext(ctx context.Context, episodeID int64) ([]NewsWindow, error) {
	var asOf int64
	var ticker string
	err := store.db.QueryRowContext(ctx, `SELECT e.start_at,a.ticker FROM anomaly_episode e JOIN asset a ON a.id=e.asset_id WHERE e.id=?`, episodeID).Scan(&asOf, &ticker)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return store.newsWindows(ctx, ticker, asOf)
}

func (store *Store) AssetTicker(ctx context.Context, id int64) (string, error) {
	var ticker string
	err := store.db.QueryRowContext(ctx, `SELECT ticker FROM asset WHERE id=?`, id).Scan(&ticker)
	return ticker, err
}

func (store *Store) NewsWindowsForAsset(ctx context.Context, ticker string, asOf int64) ([]NewsWindow, error) {
	return store.newsWindows(ctx, ticker, asOf)
}

func (store *Store) newsWindows(ctx context.Context, ticker string, asOf int64) ([]NewsWindow, error) {
	const minute = int64(time.Minute / time.Millisecond)
	rows, err := store.db.QueryContext(ctx, `SELECT a.event_id,a.source,a.title,a.url,a.published_at,a.available_at,e.category
		FROM news_article a JOIN news_event e ON e.id=a.event_id WHERE a.available_at<=?
		AND a.published_at BETWEEN ? AND ? AND NOT EXISTS(
			SELECT 1 FROM news_article newer WHERE newer.source=a.source AND newer.external_id=a.external_id AND newer.available_at>a.available_at AND newer.available_at<=?
		) ORDER BY a.published_at DESC,a.id DESC LIMIT 301`, asOf, asOf-1440*minute, asOf, asOf)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	windows := []NewsWindow{{Minutes: 30, State: "coverage_insufficient", Articles: []RelatedArticle{}}, {Minutes: 120, State: "coverage_insufficient", Articles: []RelatedArticle{}}, {Minutes: 1440, State: "coverage_insufficient", Articles: []RelatedArticle{}}}
	seen := [3]map[string]bool{{}, {}, {}}
	count := 0
	for rows.Next() {
		count++
		var article RelatedArticle
		var category string
		if err := rows.Scan(&article.EventID, &article.Source, &article.Title, &article.URL, &article.PublishedAt, &article.AvailableAt, &category); err != nil {
			return nil, err
		}
		article.Assessment = news.Assess(article.Source, category, article.Title, article.PublishedAt, asOf)
		switch {
		case news.MatchesAsset(article.Title, ticker, ticker+"USDT"):
			article.Match = "asset"
		case article.Assessment.Scope == "market":
			article.Match = "market"
		default:
			continue
		}
		for index := range windows {
			window := &windows[index]
			if asOf-article.PublishedAt > int64(window.Minutes)*minute || len(window.Articles) >= 12 || seen[index][article.EventID] {
				continue
			}
			seen[index][article.EventID] = true
			window.State = "related"
			window.Articles = append(window.Articles, article)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for index := range windows {
		window := &windows[index]
		if len(window.Articles) > 0 || count > 300 {
			continue
		}
		covered, err := store.TrackedNewsCoverage(ctx, asOf-int64(window.Minutes)*minute, asOf)
		if err != nil {
			return nil, err
		}
		if covered {
			window.State = "no_match_in_tracked_sources"
		}
	}
	return windows, nil
}
