package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"talon/internal/market"
	"talon/internal/news"
)

type TimelineFilter struct {
	From, AsOf int64
	Market     market.Kind
	AssetID    int64
	Kind       string
}

type TimelineKey struct {
	AvailableAt int64  `json:"available_at"`
	Kind        string `json:"kind"`
	ID          string `json:"id"`
}

type TimelineEvent struct {
	TimelineKey
	ObservedAt *int64      `json:"observed_at"`
	AssetID    string      `json:"asset_id,omitempty"`
	Market     market.Kind `json:"market,omitempty"`
	Label      string      `json:"label"`
	State      string      `json:"state,omitempty"`
	DetailPath string      `json:"detail_path"`
}

func (store *Store) Timeline(ctx context.Context, filter TimelineFilter, before TimelineKey, limit int) ([]TimelineEvent, *TimelineKey, bool, error) {
	var ticker string
	if filter.AssetID != 0 {
		var err error
		ticker, err = store.AssetTicker(ctx, filter.AssetID)
		if errors.Is(err, sql.ErrNoRows) {
			err = ErrNotFound
		}
		if err != nil {
			return nil, nil, false, err
		}
	}
	const scanLimit = 250
	rows, err := store.db.QueryContext(ctx, `WITH timeline(kind,id,available_at,observed_at,asset_id,market,label,state,detail_path) AS (
		SELECT 'anomaly',CAST(p.id AS TEXT),p.start_at,
			(SELECT MIN(e.observed_at) FROM anomaly_episode_member m JOIN anomaly_event e ON e.id=m.event_id
			 WHERE m.episode_id=p.id AND e.phase='triggered' AND e.available_at<=?2),
			p.asset_id,'',a.ticker,p.direction,'/anomaly-episodes/'||p.id
		FROM anomaly_episode p JOIN asset a ON a.id=p.asset_id
		WHERE (?5='' OR ?5='anomaly') AND p.start_at BETWEEN ?1 AND ?2 AND (?4=0 OR p.asset_id=?4)
		AND (?3='' OR EXISTS (SELECT 1 FROM anomaly_episode_member m JOIN anomaly_event e ON e.id=m.event_id JOIN instrument i ON i.id=e.instrument_id
			WHERE m.episode_id=p.id AND e.phase='triggered' AND e.available_at<=?2 AND i.kind=?3))
		UNION ALL
		SELECT 'signal',CAST(s.id AS TEXT),s.evaluated_at,s.cutoff_at,i.asset_id,i.kind,i.symbol,s.mode,'/strategy-signals/'||s.id
		FROM strategy_signal s JOIN instrument i ON i.id=s.instrument_id
		WHERE (?5='' OR ?5='signal') AND s.evaluated_at BETWEEN ?1 AND ?2 AND (?3='' OR i.kind=?3) AND (?4=0 OR i.asset_id=?4)
		UNION ALL
		SELECT 'news',CAST(e.id AS TEXT),e.first_available_at,NULL,NULL,'',COALESCE((SELECT a.title FROM news_article a
			WHERE a.event_id=e.id AND a.available_at<=?2 ORDER BY a.available_at DESC,a.id DESC LIMIT 1),e.category),'','/news-events/'||e.id
		FROM news_event e WHERE (?5='' OR ?5='news') AND ?3='' AND e.first_available_at BETWEEN ?1 AND ?2
		UNION ALL
		SELECT 'calendar',c.source||':'||c.event_key,c.available_at,NULLIF(c.scheduled_at,0),c.asset_id,'',c.title,
			CASE WHEN c.cancelled=1 THEN 'canceled' ELSE 'scheduled' END,'/calendar/'||c.source||'/'||c.event_key
		FROM calendar_event c WHERE (?5='' OR ?5='calendar') AND ?3='' AND c.available_at BETWEEN ?1 AND ?2 AND (?4=0 OR c.asset_id=?4)
		AND c.revision=(SELECT MAX(n.revision) FROM calendar_event n WHERE (n.source,n.event_key)=(c.source,c.event_key) AND n.available_at<=?2)
	), page AS (
		SELECT * FROM timeline WHERE ?6=0 OR (available_at,kind,id)<(?6,?7,?8)
		ORDER BY available_at DESC,kind DESC,id DESC LIMIT ?9
	)
	SELECT p.kind,p.id,p.available_at,p.observed_at,COALESCE(CAST(p.asset_id AS TEXT),''),p.market,p.label,p.state,p.detail_path,
		CASE WHEN p.kind='news' AND ?4<>0 THEN COALESCE((SELECT json_group_array(t.title) FROM (
			SELECT a.title FROM news_article a WHERE a.event_id=CAST(p.id AS INTEGER) AND a.available_at<=?2
			AND NOT EXISTS(SELECT 1 FROM news_article n WHERE n.source=a.source AND n.external_id=a.external_id AND n.available_at>a.available_at AND n.available_at<=?2)
			ORDER BY a.available_at DESC,a.id DESC LIMIT 101) t),'[]') ELSE '[]' END
	FROM page p ORDER BY p.available_at DESC,p.kind DESC,p.id DESC`, filter.From, filter.AsOf, filter.Market, filter.AssetID, filter.Kind,
		before.AvailableAt, before.Kind, before.ID, scanLimit+1)
	if err != nil {
		return nil, nil, false, err
	}
	defer rows.Close()
	result := make([]TimelineEvent, 0, limit)
	var last TimelineKey
	var hasMore, incomplete bool
	scanned := 0
	for rows.Next() {
		if scanned == scanLimit || len(result) == limit {
			hasMore = true
			break
		}
		scanned++
		var event TimelineEvent
		var titlesJSON string
		if err := rows.Scan(&event.Kind, &event.ID, &event.AvailableAt, &event.ObservedAt, &event.AssetID, &event.Market, &event.Label, &event.State, &event.DetailPath,
			&titlesJSON); err != nil {
			return nil, nil, false, err
		}
		last = event.TimelineKey
		if event.Kind == "news" && ticker != "" {
			var titles []string
			if err := json.Unmarshal([]byte(titlesJSON), &titles); err != nil {
				return nil, nil, false, err
			}
			matched := false
			for _, title := range titles[:min(100, len(titles))] {
				if news.MatchesAsset(title, ticker, ticker+"USDT") {
					event.Label = title
					matched = true
					break
				}
			}
			if !matched {
				incomplete = incomplete || len(titles) > 100
				continue
			}
		}
		result = append(result, event)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, false, err
	}
	if hasMore {
		return result, &last, incomplete, nil
	}
	return result, nil, incomplete, nil
}
