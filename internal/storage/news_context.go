package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"talon/internal/market"
	"talon/internal/news"
)

type RelatedArticle struct {
	NewsArticle
	EventID    string          `json:"event_id"`
	Match      string          `json:"match"`
	Assessment news.Assessment `json:"assessment"`
}

type NewsWindow struct {
	Minutes   int              `json:"minutes"`
	State     string           `json:"state"`
	Articles  []RelatedArticle `json:"articles"`
	Unplaced  []RelatedArticle `json:"unplaced,omitempty"`
	Matches   int              `json:"matches"`
	Truncated bool             `json:"truncated,omitempty"`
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
	rows, err := store.db.QueryContext(ctx, `SELECT a.event_id,a.id,a.source,a.title,a.url,a.published_at,a.available_at,e.category
		FROM news_article a JOIN news_event e ON e.id=a.event_id WHERE a.available_at<=?
		AND (a.published_at>0 AND a.published_at BETWEEN ? AND ? OR a.published_at=0 AND a.available_at>=?) AND NOT EXISTS(
			SELECT 1 FROM news_article newer WHERE newer.source=a.source AND newer.external_id=a.external_id AND newer.available_at>a.available_at AND newer.available_at<=?
		) ORDER BY coalesce(nullif(a.published_at,0),a.available_at) DESC,a.id DESC LIMIT 301`, asOf, asOf-1440*minute, asOf, asOf-1440*minute, asOf)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	windows := []NewsWindow{{Minutes: 30, State: "coverage_insufficient", Articles: []RelatedArticle{}}, {Minutes: 120, State: "coverage_insufficient", Articles: []RelatedArticle{}}, {Minutes: 1440, State: "coverage_insufficient", Articles: []RelatedArticle{}}}
	seen := [3]map[string]bool{{}, {}, {}}
	undated := [3]map[string]bool{{}, {}, {}}
	count := 0
	for rows.Next() {
		count++
		var article RelatedArticle
		var category string
		if err := rows.Scan(&article.EventID, &article.RevisionID, &article.Source, &article.Title, &article.URL, &article.PublishedAt, &article.AvailableAt, &category); err != nil {
			return nil, err
		}
		article.Assessment = news.Assess(article.Source, category, article.Title, article.PublishedAt, asOf)
		article.Match = matchNewsToAsset(article.Assessment, article.Title, ticker)
		if article.Match == "" {
			continue
		}
		for index := range windows {
			window := &windows[index]
			ageLimit := int64(window.Minutes) * minute
			if article.PublishedAt == 0 {
				if asOf-article.AvailableAt <= ageLimit && !undated[index][article.EventID] {
					undated[index][article.EventID] = true
					if len(window.Unplaced) < 12 {
						window.Unplaced = append(window.Unplaced, article)
					}
				}
				continue
			}
			if asOf-article.PublishedAt > ageLimit || seen[index][article.EventID] {
				continue
			}
			seen[index][article.EventID] = true
			window.Matches++
			if len(window.Articles) < 12 {
				window.Articles = append(window.Articles, article)
			}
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
		window.Truncated = count > 300
		if window.Matches > 0 {
			window.State = "related"
			continue
		}
		if window.Truncated {
			continue
		}
		if len(window.Unplaced) > 0 {
			window.State = "publication_unknown"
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

func matchNewsToAsset(assessment news.Assessment, title, ticker string) string {
	if news.MatchesAsset(title, ticker, ticker+"USDT") {
		return "asset"
	}
	if assessment.Scope == "market" {
		return "market"
	}
	return ""
}

type RelatedAnomaly struct {
	EpisodeID    string      `json:"episode_id"`
	AssetID      string      `json:"asset_id"`
	InstrumentID string      `json:"instrument_id"`
	Symbol       string      `json:"symbol"`
	Market       market.Kind `json:"market"`
	Direction    string      `json:"direction"`
	Kind         string      `json:"kind"`
	ObservedAt   int64       `json:"observed_at"`
	AsOf         int64       `json:"as_of"`
	Match        string      `json:"match"`
}

type NewsAnomalyContext struct {
	State     string           `json:"state"`
	Window    int              `json:"window_minutes"`
	Truncated bool             `json:"truncated"`
	Data      []RelatedAnomaly `json:"data"`
}

func (store *Store) NewsAnomalies(ctx context.Context, eventID, asOf int64) (NewsAnomalyContext, error) {
	const candidateLimit = 300
	const resultLimit = 20
	result := NewsAnomalyContext{State: "published_time_unknown", Window: 1440, Data: make([]RelatedAnomaly, 0)}
	var category string
	var timed bool
	err := store.db.QueryRowContext(ctx, `SELECT category,EXISTS(SELECT 1 FROM news_article a
		WHERE a.event_id=e.id AND a.available_at<=?2 AND a.published_at BETWEEN 1 AND ?2)
		FROM news_event e WHERE e.id=?1 AND e.first_available_at<=?2`, eventID, asOf).Scan(&category, &timed)
	if errors.Is(err, sql.ErrNoRows) {
		return result, ErrNotFound
	}
	if err != nil || !timed {
		return result, err
	}
	result.State = "no_recorded_match"
	rows, err := store.db.QueryContext(ctx, `WITH revisions AS (
		SELECT a.source,a.title,a.published_at,a.available_at,
		LEAD(a.available_at) OVER (PARTITION BY a.source,a.external_id ORDER BY a.available_at) AS superseded_at
		FROM news_article a WHERE a.event_id=?1 AND a.available_at<=?2
	) SELECT e.id,e.asset_id,i.id,i.symbol,i.kind,e.direction,m.kind,m.observed_at,e.start_at,asset.ticker,a.source,a.title,a.published_at
	FROM revisions a JOIN anomaly_episode e ON e.start_at BETWEEN CASE WHEN a.published_at>a.available_at THEN a.published_at ELSE a.available_at END
		AND CASE WHEN a.published_at+?3<?2 THEN a.published_at+?3 ELSE ?2 END
	JOIN anomaly_event m ON m.id=(SELECT mm.id FROM anomaly_episode_member em JOIN anomaly_event mm ON mm.id=em.event_id
		WHERE em.episode_id=e.id AND mm.phase='triggered' AND mm.available_at<=e.start_at ORDER BY mm.available_at,mm.id LIMIT 1)
	JOIN instrument i ON i.id=m.instrument_id JOIN asset ON asset.id=e.asset_id
	WHERE a.published_at>0 AND m.observed_at BETWEEN a.published_at AND e.start_at AND (a.superseded_at IS NULL OR e.start_at<a.superseded_at)
	ORDER BY e.start_at DESC,e.id DESC,a.available_at DESC LIMIT ?4`, eventID, asOf, (24 * time.Hour).Milliseconds(), candidateLimit+1)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	seen := make(map[string]int)
	for count := 0; rows.Next(); count++ {
		if count == candidateLimit {
			result.Truncated = true
			break
		}
		var related RelatedAnomaly
		var ticker, source, title string
		var publishedAt int64
		if err := rows.Scan(&related.EpisodeID, &related.AssetID, &related.InstrumentID, &related.Symbol, &related.Market, &related.Direction, &related.Kind, &related.ObservedAt,
			&related.AsOf, &ticker, &source, &title, &publishedAt); err != nil {
			return result, err
		}
		related.Match = matchNewsToAsset(news.Assess(source, category, title, publishedAt, related.AsOf), title, ticker)
		if related.Match == "" {
			continue
		}
		if previous, exists := seen[related.EpisodeID]; exists {
			if related.Match == "asset" {
				result.Data[previous] = related
			}
			continue
		}
		if len(result.Data) >= resultLimit {
			result.Truncated = true
			break
		}
		seen[related.EpisodeID] = len(result.Data)
		result.State = "related"
		result.Data = append(result.Data, related)
	}
	return result, rows.Err()
}
