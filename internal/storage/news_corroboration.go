package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"talon/internal/news"
)

var ErrInvalidNewsCorroboration = errors.New("invalid news corroboration review")
var ErrNewsNotIndependent = errors.New("news references do not qualify as independent primary sources")

type NewsCorroborationReview struct {
	ID                 string `json:"id"`
	ComparedRevisionID string `json:"compared_revision_id"`
	ComparedEventID    string `json:"compared_event_id"`
	ComparedTitle      string `json:"compared_title"`
	ComparedURL        string `json:"compared_url"`
	Verdict            string `json:"verdict"`
	Note               string `json:"note"`
	ReviewedAt         int64  `json:"reviewed_at"`
	Superseded         bool   `json:"superseded"`
	Bonus              int    `json:"bonus"`
}

type NewsCorroborationInput struct {
	EventID, RevisionID, ComparedID, ExpectedReviewID int64
	Verdict, Note                                     string
}

type newsReference struct {
	source, externalID, normalized, url string
	published, available                int64
}

func (store *Store) ReviewNewsCorroboration(ctx context.Context, input NewsCorroborationInput, stamp int64) (NewsCorroborationReview, error) {
	var result NewsCorroborationReview
	input.Note = strings.TrimSpace(input.Note)
	if input.EventID <= 0 || input.RevisionID <= 0 || input.ComparedID <= 0 || input.RevisionID == input.ComparedID || input.ExpectedReviewID < 0 || stamp <= 0 || input.Note == "" || len(input.Note) > 480 {
		return result, ErrInvalidNewsCorroboration
	}
	switch input.Verdict {
	case "independent", "syndicated", "conflict", "unknown":
	default:
		return result, ErrInvalidNewsCorroboration
	}
	err := transact(ctx, store.db, func(tx *sql.Tx) error {
		var current, prior, priorAt int64
		var anchor, compared newsReference
		err := tx.QueryRowContext(ctx, `SELECT a.id,a.source,a.external_id,a.normalized_title,a.url,a.published_at,a.available_at,
			coalesce(r.id,0),coalesce(r.reviewed_at,0) FROM news_article a LEFT JOIN news_corroboration_review r ON r.id=(
			SELECT v.id FROM news_corroboration_review v WHERE v.article_id=a.id ORDER BY v.reviewed_at DESC,v.id DESC LIMIT 1)
			WHERE a.event_id=? ORDER BY a.available_at DESC,a.id DESC LIMIT 1`, input.EventID).
			Scan(&current, &anchor.source, &anchor.externalID, &anchor.normalized, &anchor.url, &anchor.published, &anchor.available, &prior, &priorAt)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if current != input.RevisionID || prior != input.ExpectedReviewID || anchor.available > stamp || priorAt > stamp {
			return ErrConflict
		}
		var superseded bool
		err = tx.QueryRowContext(ctx, `SELECT c.event_id,c.title,c.source,c.external_id,c.normalized_title,c.url,c.published_at,c.available_at,
			EXISTS(SELECT 1 FROM news_article n WHERE n.source=c.source AND n.external_id=c.external_id AND n.available_at>c.available_at)
			FROM news_article c WHERE c.id=?`, input.ComparedID).
			Scan(&result.ComparedEventID, &result.ComparedTitle, &compared.source, &compared.externalID, &compared.normalized, &compared.url, &compared.published, &compared.available, &superseded)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if superseded || compared.available > stamp {
			return ErrConflict
		}
		if input.Verdict == "independent" && !independentReferences(anchor, compared, stamp) {
			return ErrNewsNotIndependent
		}
		var id int64
		if err := tx.QueryRowContext(ctx, `INSERT INTO news_corroboration_review(article_id,compared_article_id,verdict,note,reviewed_at)
			VALUES(?,?,?,?,?) RETURNING id`, input.RevisionID, input.ComparedID, input.Verdict, input.Note, stamp).Scan(&id); err != nil {
			return err
		}
		result.ID, result.ComparedRevisionID = strconv.FormatInt(id, 10), strconv.FormatInt(input.ComparedID, 10)
		result.Verdict, result.Note, result.ReviewedAt, result.ComparedURL = input.Verdict, input.Note, stamp, compared.url
		if result.Verdict == "independent" {
			result.Bonus = 10
		}
		return nil
	})
	return result, err
}

func independentReferences(anchor, compared newsReference, stamp int64) bool {
	one, other := news.PrimaryPublisher(anchor.source, anchor.url), news.PrimaryPublisher(compared.source, compared.url)
	if one == "" || other == "" || one == other || anchor.url == compared.url || anchor.externalID == compared.externalID || anchor.normalized == "" || anchor.normalized == compared.normalized {
		return false
	}
	const window = int64(36 * time.Hour / time.Millisecond)
	return anchor.published > 0 && anchor.published <= stamp && compared.published > 0 && compared.published <= stamp && max(anchor.published, compared.published)-min(anchor.published, compared.published) <= window
}

func (store *Store) attachNewsCorroboration(ctx context.Context, events []NewsEvent, asOf int64) error {
	if len(events) == 0 {
		return nil
	}
	keys := make([]string, 0, len(events))
	byRevision := make(map[string]*NewsEvent, len(events))
	for index := range events {
		event := &events[index]
		keys = append(keys, event.RevisionID)
		byRevision[event.RevisionID] = event
	}
	encoded, err := json.Marshal(keys)
	if err != nil {
		return err
	}
	rows, err := store.db.QueryContext(ctx, `SELECT r.article_id,r.id,c.id,c.event_id,c.title,c.url,r.verdict,r.note,r.reviewed_at,
		EXISTS(SELECT 1 FROM news_article n WHERE n.source=c.source AND n.external_id=c.external_id AND n.available_at>c.available_at AND n.available_at<=?2)
		FROM json_each(?1) k JOIN news_corroboration_review r ON r.id=(SELECT v.id FROM news_corroboration_review v
		WHERE v.article_id=cast(k.value AS INTEGER) AND v.reviewed_at<=?2 ORDER BY v.reviewed_at DESC,v.id DESC LIMIT 1)
		JOIN news_article c ON c.id=r.compared_article_id AND c.available_at<=?2`, string(encoded), asOf)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var revision string
		var review NewsCorroborationReview
		if err := rows.Scan(&revision, &review.ID, &review.ComparedRevisionID, &review.ComparedEventID, &review.ComparedTitle, &review.ComparedURL, &review.Verdict, &review.Note, &review.ReviewedAt, &review.Superseded); err != nil {
			return err
		}
		event := byRevision[revision]
		if event == nil {
			continue
		}
		if review.Verdict == "independent" && !review.Superseded {
			review.Bonus = min(10, 100-event.Assessment.Credibility)
			event.Assessment.Credibility += review.Bonus
		}
		event.Corroboration = &review
	}
	return rows.Err()
}
