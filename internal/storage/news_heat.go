package storage

import (
	"context"
	"time"

	"talon/internal/news"
)

const (
	newsHeatDay         = int64(24 * time.Hour / time.Millisecond)
	newsHeatBaseline    = 30
	newsHeatMinSamples  = 27
	newsHeatMaxArticles = 300
)

type NewsHeatPoint struct {
	From   int64  `json:"from"`
	To     int64  `json:"to"`
	Status string `json:"status"`
	Events int    `json:"events"`
	Total  *int   `json:"total"`
}

type NewsHeat struct {
	Version         int             `json:"version"`
	Ticker          string          `json:"ticker"`
	Sources         []string        `json:"sources"`
	Status          string          `json:"status"`
	Current         NewsHeatPoint   `json:"current"`
	Baseline        []NewsHeatPoint `json:"baseline"`
	BaselineSamples int             `json:"baseline_samples"`
	MinimumSamples  int             `json:"minimum_samples"`
	Percentile      *float64        `json:"percentile"`
}

func (store *Store) NewsHeat(ctx context.Context, ticker string, end int64) (NewsHeat, error) {
	result := NewsHeat{Version: 1, Ticker: ticker, MinimumSamples: newsHeatMinSamples, Baseline: make([]NewsHeatPoint, 0, newsHeatBaseline)}
	for _, source := range news.Sources() {
		result.Sources = append(result.Sources, source.Key)
	}
	current, err := store.newsHeatPoint(ctx, ticker, end)
	if err != nil {
		return result, err
	}
	result.Current, result.Status = current, current.Status
	if current.Total == nil {
		return result, nil
	}
	less, equal := 0, 0
	for offset := int64(1); offset <= newsHeatBaseline; offset++ {
		point, err := store.newsHeatPoint(ctx, ticker, end-offset*newsHeatDay)
		if err != nil {
			return result, err
		}
		result.Baseline = append(result.Baseline, point)
		if point.Total == nil {
			continue
		}
		result.BaselineSamples++
		if *point.Total < *current.Total {
			less++
		} else if *point.Total == *current.Total {
			equal++
		}
	}
	if result.BaselineSamples < newsHeatMinSamples {
		result.Status = "warmup"
		return result, nil
	}
	rank := 50 * float64(2*less+equal) / float64(result.BaselineSamples)
	result.Percentile = &rank
	return result, nil
}

func (store *Store) newsHeatPoint(ctx context.Context, ticker string, end int64) (NewsHeatPoint, error) {
	point := NewsHeatPoint{From: end - newsHeatDay, To: end, Status: "coverage_insufficient"}
	covered, err := store.TrackedNewsCoverage(ctx, point.From, end)
	if err != nil || !covered {
		return point, err
	}
	rows, err := store.db.QueryContext(ctx, `WITH candidates AS (
		SELECT event_id FROM news_article WHERE source<>'manual' AND available_at<=? AND (published_at>=? AND published_at<? OR published_at=0 AND available_at>=?) LIMIT 301
	) SELECT a.event_id,a.source,a.title,a.published_at,e.category FROM candidates
		JOIN news_event e ON e.id=candidates.event_id JOIN news_article a ON a.id=(SELECT current.id FROM news_article current
		WHERE current.event_id=e.id AND current.source<>'manual' AND current.available_at<=? ORDER BY current.available_at DESC,current.id DESC LIMIT 1)`, end, point.From, end, point.From, end)
	if err != nil {
		return point, err
	}
	defer rows.Close()
	total, scanned, events := 0, 0, 0
	undated := false
	seen := make(map[int64]bool)
	for rows.Next() {
		scanned++
		var id, published int64
		var source, title, category string
		if err := rows.Scan(&id, &source, &title, &published, &category); err != nil {
			return point, err
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		assessment := news.AssessWithAssetMatch(source, category, title, published, end, len(news.ExplicitPairs(title)) > 0)
		if matchNewsToAsset(assessment, title, ticker) == "" {
			continue
		}
		if published == 0 {
			undated = true
		} else if published >= point.From && published < end && assessment.Importance != nil {
			total += *assessment.Importance
			events++
		}
	}
	if err := rows.Err(); err != nil {
		return point, err
	}
	switch {
	case scanned > newsHeatMaxArticles:
		point.Status = "scan_limit"
	case undated:
		point.Status = "publication_unknown"
	default:
		point.Status, point.Events, point.Total = "ready", events, &total
	}
	return point, nil
}
