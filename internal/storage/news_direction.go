package storage

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"talon/internal/news"
	"time"
)

var ErrInvalidNewsReview = errors.New("invalid news direction review")

type NewsDirectionReview struct {
	ID         string `json:"id"`
	Direction  string `json:"direction"`
	Note       string `json:"note"`
	ReviewedAt int64  `json:"reviewed_at"`
}

func (review NewsDirectionReview) exists() *NewsDirectionReview {
	if review.ID == "" {
		return nil
	}
	return &review
}

const newsReviewFields = `COALESCE(CAST(review.id AS TEXT),''),COALESCE(review.direction,''),COALESCE(review.note,''),COALESCE(review.reviewed_at,0)`
const newsReviewJoin = ` LEFT JOIN news_direction_review review ON review.id=(SELECT r.id FROM news_direction_review r
	WHERE r.article_id=a.id AND r.reviewed_at<=? ORDER BY r.reviewed_at DESC,r.id DESC LIMIT 1) `

func (store *Store) ReviewNewsDirection(ctx context.Context, event, revision, expectedReview int64, direction, note string, stamp int64) (NewsDirectionReview, error) {
	var result NewsDirectionReview
	note = strings.TrimSpace(note)
	if direction != "positive" && direction != "negative" && direction != "neutral" && direction != "unknown" || note == "" || len(note) > 480 {
		return result, ErrInvalidNewsReview
	}
	err := transact(ctx, store.db, func(tx *sql.Tx) error {
		var current, articleAt, reviewID, lastReviewed int64
		err := tx.QueryRowContext(ctx, `SELECT a.id,a.available_at,COALESCE(review.id,0),COALESCE(review.reviewed_at,0) FROM news_article a
			LEFT JOIN news_direction_review review ON review.id=(SELECT r.id FROM news_direction_review r WHERE r.article_id=a.id ORDER BY r.reviewed_at DESC,r.id DESC LIMIT 1)
			WHERE a.event_id=? ORDER BY a.available_at DESC,a.id DESC LIMIT 1`, event).Scan(&current, &articleAt, &reviewID, &lastReviewed)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if current != revision || reviewID != expectedReview || articleAt > stamp || lastReviewed > stamp {
			return ErrConflict
		}
		var id int64
		result.Direction, result.Note, result.ReviewedAt = direction, note, stamp
		if err := tx.QueryRowContext(ctx, `INSERT INTO news_direction_review(article_id,direction,note,reviewed_at) VALUES(?,?,?,?) RETURNING id`, current, direction, note, result.ReviewedAt).Scan(&id); err != nil {
			return err
		}
		result.ID = strconv.FormatInt(id, 10)
		return nil
	})
	return result, err
}

type DirectionalNewsWindow struct {
	available bool
	entries   []directionalNewsEntry
}

type directionalNewsEntry struct {
	id, title      string
	category       string
	assessed       news.Assessment
	direction      string
	conflicted     bool
	previousTitles []string
}

type DirectionalNewsImpact struct {
	State            string
	Positive         *float64
	Negative         *float64
	MajorNegativeIDs []string
}

func (store *Store) DirectionalNews(ctx context.Context, cutoff int64) (DirectionalNewsWindow, error) {
	var result DirectionalNewsWindow
	start := cutoff - (24 * time.Hour).Milliseconds()
	covered, err := store.TrackedNewsCoverage(ctx, start, cutoff)
	if err != nil || !covered {
		return result, err
	}
	rows, err := store.db.QueryContext(ctx, `WITH candidates AS (
		SELECT event_id,title FROM news_article WHERE available_at<=? AND (published_at>? AND published_at<=? OR published_at=0 AND available_at>?)
		LIMIT 301
	) SELECT a.event_id,a.source,a.title,a.published_at,e.category,COALESCE(review.direction,''),candidates.title,
		coalesce((SELECT v.verdict='conflict' FROM news_corroboration_review v WHERE v.article_id=a.id AND v.reviewed_at<=? ORDER BY v.reviewed_at DESC,v.id DESC LIMIT 1),0)
		FROM candidates JOIN news_event e ON e.id=candidates.event_id JOIN news_article a ON a.id=(
			SELECT current.id FROM news_article current WHERE current.event_id=e.id AND current.available_at<=? ORDER BY current.available_at DESC,current.id DESC LIMIT 1
		)`+newsReviewJoin+`ORDER BY a.available_at DESC,a.id DESC`, cutoff, start, cutoff, start, cutoff, cutoff, cutoff)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		count++
		var entry directionalNewsEntry
		var source, category, prior string
		var published int64
		if err := rows.Scan(&entry.id, &source, &entry.title, &published, &category, &entry.direction, &prior, &entry.conflicted); err != nil {
			return result, err
		}
		last := len(result.entries) - 1
		if last < 0 || result.entries[last].id != entry.id {
			entry.category = category
			entry.assessed = news.AssessWithAssetMatch(source, category, entry.title, published, cutoff, len(news.ExplicitPairs(entry.title)) > 0)
			if published <= start {
				entry.assessed.Importance = nil
			}
			result.entries = append(result.entries, entry)
			last++
		}
		if prior != entry.title {
			result.entries[last].previousTitles = append(result.entries[last].previousTitles, prior)
		}
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	result.available = count <= 300
	return result, nil
}

func (window DirectionalNewsWindow) ForAsset(ticker string) DirectionalNewsImpact {
	result := DirectionalNewsImpact{State: "coverage_insufficient"}
	if !window.available {
		return result
	}
	var positive, negative float64
	for _, entry := range window.entries {
		match := matchNewsToAsset(entry.assessed, entry.title, ticker)
		if match == "" {
			for _, title := range entry.previousTitles {
				if matchNewsToAsset(news.Assess("", entry.category, title, 0, 0), title, ticker) != "" {
					if entry.direction != "neutral" || entry.conflicted {
						return DirectionalNewsImpact{State: "unreviewed"}
					}
					break
				}
			}
			continue
		}
		if entry.conflicted || entry.direction == "" || entry.direction == "unknown" || entry.assessed.Importance == nil && entry.direction != "neutral" {
			return DirectionalNewsImpact{State: "unreviewed"}
		}
		switch entry.direction {
		case "positive":
			positive = max(positive, float64(*entry.assessed.Importance))
		case "negative":
			importance := *entry.assessed.Importance
			negative = max(negative, float64(importance))
			if importance >= 70 {
				result.MajorNegativeIDs = append(result.MajorNegativeIDs, entry.id)
			}
		}
	}
	result.State, result.Positive, result.Negative = "ready", &positive, &negative
	return result
}
