package storage

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"talon/internal/news"
	"time"
	"unicode"
)

func (store *Store) NewsSources(ctx context.Context) ([]news.Source, error) {
	return store.sourceStates(ctx, news.Sources())
}

func (store *Store) NewsAndCalendarSources(ctx context.Context) ([]news.Source, error) {
	sources := append(news.Sources(), news.Source{Key: "fomc_calendar", Name: "美联储会议日历", Category: "macro", URL: news.FOMCURL})
	return store.sourceStates(ctx, sources)
}

type sourceQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (store *Store) sourceStates(ctx context.Context, sources []news.Source) ([]news.Source, error) {
	err := transact(ctx, store.db, func(tx *sql.Tx) error {
		for index := range sources {
			updated, err := readSource(ctx, tx, sources[index])
			if err != nil {
				return err
			}
			sources[index] = updated
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return sources, nil
}

func (store *Store) NewsSource(ctx context.Context, source news.Source) (news.Source, error) {
	return readSource(ctx, store.db, source)
}

func readSource(ctx context.Context, query sourceQueryer, source news.Source) (news.Source, error) {
	source.Status = "pending"
	err := query.QueryRowContext(ctx, `SELECT etag,last_modified,status,checked_at,success_at,next_at,error FROM news_source WHERE key=?`, source.Key).
		Scan(&source.ETag, &source.LastModified, &source.Status, &source.CheckedAt, &source.SuccessAt, &source.NextAt, &source.Error)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return source, err
}

func (store *Store) SaveNews(ctx context.Context, source news.Source, articles []news.Article) error {
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		for _, article := range articles {
			if err := saveArticle(ctx, tx, source, article); err != nil {
				return err
			}
		}
		if source.Status != "" {
			if err := recordNewsCoverage(ctx, tx, source); err != nil {
				return err
			}
		}
		return saveSource(ctx, tx, source)
	})
}

func recordNewsCoverage(ctx context.Context, tx *sql.Tx, source news.Source) error {
	var previousStart, previousAt int64
	var healthy bool
	err := tx.QueryRowContext(ctx, `SELECT started_at,sampled_at,healthy FROM news_coverage WHERE source=? ORDER BY sampled_at DESC LIMIT 1`, source.Key).Scan(&previousStart, &previousAt, &healthy)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if source.CheckedAt <= previousAt {
		return nil
	}
	const maximum = int64(7 * time.Minute / time.Millisecond)
	start := source.CheckedAt
	if source.Status == "ready" && healthy && source.CheckedAt-previousAt <= maximum {
		start = previousStart
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO news_coverage VALUES(?,?,?,?) ON CONFLICT DO NOTHING`, source.Key, start, source.CheckedAt, source.Status == "ready"); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM news_coverage WHERE source=? AND sampled_at<?`, source.Key, source.CheckedAt-33*newsHeatDay)
	return err
}

func (store *Store) TrackedNewsCoverage(ctx context.Context, from, asOf int64) (bool, error) {
	return store.trackedNewsCoverage(ctx, from, asOf, false)
}

func (store *Store) TrackedPolicyCoverage(ctx context.Context, from, asOf int64) (bool, error) {
	return store.trackedNewsCoverage(ctx, from, asOf, true)
}

func (store *Store) trackedNewsCoverage(ctx context.Context, from, asOf int64, policyOnly bool) (bool, error) {
	const maximum = int64(7 * time.Minute / time.Millisecond)
	for _, source := range news.Sources() {
		if policyOnly && !news.OfficialPolicy(source.Key, source.Category) {
			continue
		}
		var start, latest int64
		var healthy bool
		err := store.db.QueryRowContext(ctx, `SELECT started_at,sampled_at,healthy FROM news_coverage WHERE source=? AND sampled_at<=? ORDER BY sampled_at DESC LIMIT 1`, source.Key, asOf).Scan(&start, &latest, &healthy)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !healthy || start > from || latest < asOf-maximum {
			return false, nil
		}
	}
	return true, nil
}

func saveSource(ctx context.Context, tx *sql.Tx, source news.Source) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO news_source VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(key) DO UPDATE SET
		etag=excluded.etag,last_modified=excluded.last_modified,status=excluded.status,checked_at=excluded.checked_at,success_at=excluded.success_at,next_at=excluded.next_at,error=excluded.error
		WHERE excluded.checked_at>=news_source.checked_at`, source.Key, source.ETag, source.LastModified, source.Status, source.CheckedAt, source.SuccessAt, source.NextAt, source.Error)
	return err
}

func normalizeTitle(title string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(title), func(value rune) bool { return !unicode.IsLetter(value) && !unicode.IsNumber(value) }), " ")
}

func saveArticle(ctx context.Context, tx *sql.Tx, source news.Source, article news.Article) error {
	var event, published, lastAt int64
	var title, address string
	err := tx.QueryRowContext(ctx, `SELECT event_id,title,url,published_at,available_at FROM news_article WHERE source=? AND external_id=? ORDER BY available_at DESC LIMIT 1`, source.Key, article.ExternalID).
		Scan(&event, &title, &address, &published, &lastAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if lastAt >= source.CheckedAt || (title == article.Title && address == article.URL && published == article.PublishedAt) {
		return nil
	}
	normalized := normalizeTitle(article.Title)
	if event == 0 {
		const tolerance = int64(36 * time.Hour / time.Millisecond)
		err = tx.QueryRowContext(ctx, `SELECT event_id FROM news_article WHERE url=? OR
			(?<>'' AND ? > 0 AND normalized_title=? AND published_at>0 AND published_at BETWEEN ? AND ?)
			ORDER BY available_at,id LIMIT 1`, article.URL, normalized, article.PublishedAt, normalized, article.PublishedAt-tolerance, article.PublishedAt+tolerance).Scan(&event)
		if errors.Is(err, sql.ErrNoRows) {
			err = tx.QueryRowContext(ctx, `INSERT INTO news_event(category,first_available_at) VALUES(?,?) RETURNING id`, source.Category, source.CheckedAt).Scan(&event)
		}
		if err != nil {
			return err
		}
	}
	var articleID int64
	err = tx.QueryRowContext(ctx, `INSERT INTO news_article(event_id,source,external_id,title,normalized_title,url,published_at,available_at)
		VALUES(?,?,?,?,?,?,?,?) RETURNING id`, event, source.Key, article.ExternalID, article.Title, normalized, article.URL, article.PublishedAt, source.CheckedAt).Scan(&articleID)
	if err != nil {
		return err
	}
	return registerNewsAlert(ctx, tx, event, articleID, source, article)
}

func (store *Store) SaveManualArticle(ctx context.Context, category string, article news.Article, now int64) error {
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		return saveArticle(ctx, tx, news.Source{Key: "manual", Category: category, CheckedAt: now}, article)
	})
}

type NewsAlert struct {
	EventID      string `json:"event_id"`
	Title        string `json:"title"`
	URL          string `json:"url"`
	Importance   int    `json:"importance"`
	EmittedAt    int64  `json:"emitted_at"`
	Category     string `json:"category"`
	Source       string `json:"source"`
	Rule         string `json:"rule"`
	MonitorCount int    `json:"monitor_count"`
}

func (store *Store) NewsAlerts(ctx context.Context) ([]NewsAlert, error) {
	rows, err := store.db.QueryContext(ctx, newsAlertSelect+` ORDER BY n.emitted_at DESC,n.event_id DESC LIMIT 20`)
	return scanNewsAlerts(rows, err)
}

func (store *Store) OfficialPolicyAlerts(ctx context.Context, from, to int64) ([]NewsAlert, error) {
	rows, err := store.db.QueryContext(ctx, newsAlertSelect+` WHERE n.rule_key='S022' AND n.emitted_at>? AND n.emitted_at<=? ORDER BY n.emitted_at DESC,n.event_id DESC`, from, to)
	return scanNewsAlerts(rows, err)
}

const newsAlertSelect = `SELECT n.event_id,a.title,a.url,n.importance,n.emitted_at,e.category,a.source,n.rule_key,
	(SELECT count(*) FROM news_monitor_request m WHERE m.event_id=n.event_id)
	FROM news_alert n JOIN news_article a ON a.id=n.article_id JOIN news_event e ON e.id=n.event_id`

func scanNewsAlerts(rows *sql.Rows, err error) ([]NewsAlert, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]NewsAlert, 0)
	for rows.Next() {
		var item NewsAlert
		if err := rows.Scan(&item.EventID, &item.Title, &item.URL, &item.Importance, &item.EmittedAt, &item.Category, &item.Source, &item.Rule, &item.MonitorCount); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

type NewsArticle struct {
	RevisionID  string `json:"revision_id"`
	Source      string `json:"source"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	PublishedAt int64  `json:"published_at"`
	AvailableAt int64  `json:"available_at"`
}

type NewsEvent struct {
	ID                string                   `json:"id"`
	Category          string                   `json:"category"`
	FirstAvailableAt  int64                    `json:"first_available_at"`
	Articles          []NewsArticle            `json:"articles"`
	Assessment        news.Assessment          `json:"assessment"`
	RevisionID        string                   `json:"revision_id"`
	DirectionReview   *NewsDirectionReview     `json:"direction_review"`
	Corroboration     *NewsCorroborationReview `json:"corroboration"`
	ArticlesTruncated bool                     `json:"articles_truncated,omitempty"`
}

func (store *Store) NewsEvents(ctx context.Context, category string, asOf int64, limit int) ([]NewsEvent, error) {
	rows, err := store.db.QueryContext(ctx, `WITH newest AS (
		SELECT e.id,e.category,e.first_available_at,MAX(a.available_at) AS latest FROM news_event e JOIN news_article a ON a.event_id=e.id
		WHERE a.available_at<=? AND (?='' OR e.category=?) GROUP BY e.id ORDER BY latest DESC,e.id DESC LIMIT ?
	) SELECT e.id,e.category,e.first_available_at,a.source,a.title,a.url,a.published_at,a.available_at,a.id,`+newsReviewFields+` FROM newest e JOIN news_article a ON a.event_id=e.id`+newsReviewJoin+`
	WHERE a.available_at<=? ORDER BY e.latest DESC,e.id DESC,a.available_at DESC,a.id DESC`, asOf, category, category, limit, asOf, asOf)
	events, err := scanNewsEvents(rows, err, asOf)
	if err == nil {
		err = store.attachNewsCorroboration(ctx, events, asOf)
	}
	return events, err
}

type NewsEventFilter struct {
	Category string
	AssetID  int64
	From, To int64
}

func (store *Store) FilterNewsEvents(ctx context.Context, filter NewsEventFilter, asOf int64, limit int) ([]NewsEvent, bool, error) {
	var ticker string
	if filter.AssetID != 0 {
		var err error
		ticker, err = store.AssetTicker(ctx, filter.AssetID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, ErrNotFound
		}
		if err != nil {
			return nil, false, err
		}
	}
	const candidateLimit = 300
	rows, err := store.db.QueryContext(ctx, `WITH visible AS (
		SELECT a.* FROM news_article a JOIN news_event e ON a.event_id=e.id WHERE a.available_at<=$1 AND ($2='' OR e.category=$2)
		AND NOT EXISTS (SELECT 1 FROM news_article next WHERE next.source=a.source AND next.external_id=a.external_id
			AND next.available_at>a.available_at AND next.available_at<=$1)
	), newest AS (
		SELECT e.id,e.category,e.first_available_at,MAX(a.available_at) AS latest FROM news_event e JOIN visible a ON a.event_id=e.id
		WHERE ($3=0 AND $4=0 OR a.published_at>0 AND a.published_at<=$1 AND ($3=0 OR a.published_at>=$3) AND ($4=0 OR a.published_at<$4))
		GROUP BY e.id ORDER BY latest DESC,e.id DESC LIMIT $5
	), ranked AS (
		SELECT a.*,ROW_NUMBER() OVER(PARTITION BY a.event_id ORDER BY a.available_at DESC,a.id DESC) AS position
		FROM visible a JOIN newest e ON e.id=a.event_id
	) SELECT e.id,e.category,e.first_available_at,a.source,a.title,a.url,a.published_at,a.available_at,a.id,`+newsReviewFields+`
		FROM newest e JOIN ranked a ON a.event_id=e.id`+newsReviewJoin+`WHERE a.position<=101
		ORDER BY e.latest DESC,e.id DESC,a.available_at DESC,a.id DESC`, asOf, filter.Category, filter.From, filter.To, candidateLimit+1, asOf)
	events, err := scanNewsEvents(rows, err, asOf)
	if err != nil {
		return nil, false, err
	}
	result := make([]NewsEvent, 0, min(limit, len(events)))
	truncated := len(events) > candidateLimit
	for _, event := range events[:min(len(events), candidateLimit)] {
		truncated = truncated || event.ArticlesTruncated
		for _, article := range event.Articles {
			if (filter.From != 0 || filter.To != 0) && (article.PublishedAt <= 0 || article.PublishedAt > asOf || article.PublishedAt < filter.From || filter.To != 0 && article.PublishedAt >= filter.To) {
				continue
			}
			if ticker != "" && !news.MatchesAsset(article.Title, ticker, ticker+"USDT") {
				continue
			}
			if len(result) == limit {
				truncated = true
				break
			}
			result = append(result, event)
			break
		}
	}
	if err := store.attachNewsCorroboration(ctx, result, asOf); err != nil {
		return nil, false, err
	}
	return result, truncated, nil
}

func (store *Store) NewsEvent(ctx context.Context, id, asOf int64) (NewsEvent, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT e.id,e.category,e.first_available_at,a.source,a.title,a.url,a.published_at,a.available_at,a.id,`+newsReviewFields+`
		FROM news_event e JOIN news_article a ON a.event_id=e.id`+newsReviewJoin+`WHERE e.id=? AND a.available_at<=? ORDER BY a.available_at DESC,a.id DESC LIMIT 100`, asOf, id, asOf)
	items, err := scanNewsEvents(rows, err, asOf)
	if err != nil {
		return NewsEvent{}, err
	}
	if len(items) != 1 {
		return NewsEvent{}, ErrNotFound
	}
	if err := store.attachNewsCorroboration(ctx, items, asOf); err != nil {
		return NewsEvent{}, err
	}
	return items[0], nil
}

func scanNewsEvents(rows *sql.Rows, err error, asOf int64) ([]NewsEvent, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]NewsEvent, 0)
	for rows.Next() {
		var event NewsEvent
		var article NewsArticle
		var review NewsDirectionReview
		if err := rows.Scan(&event.ID, &event.Category, &event.FirstAvailableAt, &article.Source, &article.Title, &article.URL, &article.PublishedAt, &article.AvailableAt, &event.RevisionID, &review.ID, &review.Direction, &review.Note, &review.ReviewedAt); err != nil {
			return nil, err
		}
		if len(events) == 0 || events[len(events)-1].ID != event.ID {
			event.Assessment = news.AssessWithAssetMatch(article.Source, event.Category, article.Title, article.PublishedAt, asOf, len(news.ExplicitPairs(article.Title)) > 0)
			event.DirectionReview = review.exists()
			events = append(events, event)
		}
		article.RevisionID = event.RevisionID
		last := &events[len(events)-1]
		if len(last.Articles) < 100 {
			last.Articles = append(last.Articles, article)
		} else {
			last.ArticlesTruncated = true
		}
	}
	return events, rows.Err()
}
