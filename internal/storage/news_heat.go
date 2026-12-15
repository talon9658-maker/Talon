package storage

import (
	"context"
	"sort"
	"strconv"
	"time"

	"talon/internal/news"
)

const (
	newsHeatDay         = int64(24 * time.Hour / time.Millisecond)
	newsHeatBaseline    = 30
	newsHeatMinSamples  = 27
	newsHeatMaxArticles = 300
	newsHeatMaxWatch    = 50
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
	rank := newsHeatPercentile(less, equal, result.BaselineSamples)
	result.Percentile = &rank
	return result, nil
}

func newsHeatPercentile(less, equal, samples int) float64 {
	return 50 * float64(2*less+equal) / float64(samples)
}

type NewsHeatRankRow struct {
	AssetID    string        `json:"asset_id"`
	Ticker     string        `json:"ticker"`
	Current    NewsHeatPoint `json:"current"`
	Samples    int           `json:"baseline_samples"`
	Percentile *float64      `json:"percentile"`
}

type NewsHeatRanking struct {
	AsOf           int64             `json:"as_of"`
	Status         string            `json:"status"`
	Watched        int               `json:"watched"`
	Ranked         int               `json:"ranked"`
	MaximumWatch   int               `json:"maximum_watch"`
	MinimumSamples int               `json:"minimum_samples"`
	Data           []NewsHeatRankRow `json:"data"`
}

func (store *Store) NewsHeatRanking(ctx context.Context, end int64) (NewsHeatRanking, error) {
	result := NewsHeatRanking{AsOf: end, Status: "no_watch", MaximumWatch: newsHeatMaxWatch, MinimumSamples: newsHeatMinSamples, Data: make([]NewsHeatRankRow, 0)}
	rows, err := store.db.QueryContext(ctx, `SELECT a.id,a.ticker,count(*) OVER () FROM watch w JOIN asset a ON a.id=w.asset_id WHERE w.watched=1 ORDER BY a.id LIMIT ?`, newsHeatMaxWatch)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var row NewsHeatRankRow
		if err := rows.Scan(&id, &row.Ticker, &result.Watched); err != nil {
			return result, err
		}
		row.AssetID = strconv.FormatInt(id, 10)
		result.Data = append(result.Data, row)
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	if result.Watched == 0 {
		return result, nil
	}
	if result.Watched > newsHeatMaxWatch {
		result.Status = "watch_limit"
		result.Data = result.Data[:0]
		return result, nil
	}
	current, err := store.readNewsHeatWindow(ctx, end)
	if err != nil {
		return result, err
	}
	result.Status = current.point.Status
	hasUsable := false
	for index := range result.Data {
		row := &result.Data[index]
		row.Current = current.forAsset(row.Ticker)
		hasUsable = hasUsable || row.Current.Total != nil
	}
	if !hasUsable {
		if result.Status == "ready" {
			result.Status = "publication_unknown"
		}
		return result, nil
	}
	less, equal := make([]int, result.Watched), make([]int, result.Watched)
	for offset := int64(1); offset <= newsHeatBaseline; offset++ {
		window, err := store.readNewsHeatWindow(ctx, end-offset*newsHeatDay)
		if err != nil {
			return result, err
		}
		if window.point.Status != "ready" {
			continue
		}
		for index := range result.Data {
			if err := ctx.Err(); err != nil {
				return result, err
			}
			row := &result.Data[index]
			if row.Current.Total == nil {
				continue
			}
			point := window.forAsset(row.Ticker)
			if point.Total == nil {
				continue
			}
			row.Samples++
			switch {
			case *point.Total < *row.Current.Total:
				less[index]++
			case *point.Total == *row.Current.Total:
				equal[index]++
			}
		}
	}
	for index := range result.Data {
		row := &result.Data[index]
		if row.Samples >= newsHeatMinSamples {
			rank := newsHeatPercentile(less[index], equal[index], row.Samples)
			row.Percentile = &rank
			result.Ranked++
		}
	}
	if result.Ranked == 0 {
		result.Status = "warmup"
	}
	sort.SliceStable(result.Data, func(left, right int) bool {
		one, other := result.Data[left], result.Data[right]
		if (one.Percentile == nil) != (other.Percentile == nil) {
			return one.Percentile != nil
		}
		if one.Percentile != nil && *one.Percentile != *other.Percentile {
			return *one.Percentile > *other.Percentile
		}
		if one.Percentile != nil && *one.Current.Total != *other.Current.Total {
			return *one.Current.Total > *other.Current.Total
		}
		return one.Ticker < other.Ticker
	})
	return result, nil
}

type heatArticle struct {
	assessment news.Assessment
	title      string
	published  int64
}

type newsHeatWindow struct {
	point    NewsHeatPoint
	articles []heatArticle
}

func (store *Store) newsHeatPoint(ctx context.Context, ticker string, end int64) (NewsHeatPoint, error) {
	window, err := store.readNewsHeatWindow(ctx, end)
	return window.forAsset(ticker), err
}

func (store *Store) readNewsHeatWindow(ctx context.Context, end int64) (newsHeatWindow, error) {
	window := newsHeatWindow{point: NewsHeatPoint{From: end - newsHeatDay, To: end, Status: "coverage_insufficient"}}
	covered, err := store.TrackedNewsCoverage(ctx, window.point.From, end)
	if err != nil || !covered {
		return window, err
	}
	rows, err := store.db.QueryContext(ctx, `WITH candidates AS (
		SELECT event_id FROM news_article WHERE source<>'manual' AND available_at<=? AND (published_at>=? AND published_at<? OR published_at=0 AND available_at>=?) LIMIT 301
	) SELECT a.event_id,a.source,a.title,a.published_at,e.category FROM candidates
		JOIN news_event e ON e.id=candidates.event_id JOIN news_article a ON a.id=(SELECT current.id FROM news_article current
		WHERE current.event_id=e.id AND current.source<>'manual' AND current.available_at<=? ORDER BY current.available_at DESC,current.id DESC LIMIT 1)`, end, window.point.From, end, window.point.From, end)
	if err != nil {
		return window, err
	}
	defer rows.Close()
	scanned := 0
	seen := make(map[int64]bool)
	for rows.Next() {
		scanned++
		var id, published int64
		var source, title, category string
		if err := rows.Scan(&id, &source, &title, &published, &category); err != nil {
			return window, err
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		assessment := news.AssessWithAssetMatch(source, category, title, published, end, len(news.ExplicitPairs(title)) > 0)
		window.articles = append(window.articles, heatArticle{assessment, title, published})
	}
	if err := rows.Err(); err != nil {
		return window, err
	}
	window.point.Status = "ready"
	if scanned > newsHeatMaxArticles {
		window.point.Status = "scan_limit"
	}
	return window, nil
}

func (window newsHeatWindow) forAsset(ticker string) NewsHeatPoint {
	point := window.point
	if point.Status != "ready" {
		return point
	}
	total, events := 0, 0
	for _, article := range window.articles {
		if matchNewsToAsset(article.assessment, article.title, ticker) == "" {
			continue
		}
		if article.published == 0 {
			point.Status = "publication_unknown"
			return point
		}
		if article.published >= point.From && article.published < point.To && article.assessment.Importance != nil {
			total += *article.assessment.Importance
			events++
		}
	}
	point.Events, point.Total = events, &total
	return point
}
