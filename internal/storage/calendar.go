package storage

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"talon/internal/news"
	"time"
)

type CalendarVersion struct {
	news.CalendarEntry
	Revision    int   `json:"revision"`
	AvailableAt int64 `json:"available_at"`
}

const calendarColumns = `event_key,title,category,source,url,time_zone,local_date,scheduled_at,prior,forecast,actual,importance,COALESCE(CAST(asset_id AS TEXT),''),cancelled,revision,available_at`

type rowScanner interface{ Scan(...any) error }

func scanCalendar(row rowScanner, entry *CalendarVersion) error {
	return row.Scan(&entry.Key, &entry.Title, &entry.Category, &entry.Source, &entry.URL, &entry.TimeZone, &entry.LocalDate, &entry.ScheduledAt, &entry.Prior, &entry.Forecast, &entry.Actual, &entry.Importance, &entry.AssetID, &entry.Cancelled, &entry.Revision, &entry.AvailableAt)
}

func saveCalendar(ctx context.Context, tx *sql.Tx, entry news.CalendarEntry, expected int, at int64) (CalendarVersion, error) {
	var previous CalendarVersion
	err := scanCalendar(tx.QueryRowContext(ctx, `SELECT `+calendarColumns+` FROM calendar_event WHERE source=? AND event_key=? ORDER BY revision DESC LIMIT 1`, entry.Source, entry.Key), &previous)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return previous, err
	}
	if expected >= 0 && expected != previous.Revision {
		return previous, ErrConflict
	}
	if entry == previous.CalendarEntry {
		return previous, nil
	}
	if at < previous.AvailableAt {
		return previous, ErrConflict
	}
	var asset any
	if entry.AssetID != "" {
		id, err := strconv.ParseInt(entry.AssetID, 10, 64)
		if err != nil {
			return previous, err
		}
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM asset WHERE id=?)`, id).Scan(&exists); err != nil {
			return previous, err
		}
		if !exists {
			return previous, ErrNotFound
		}
		asset = id
	}
	version := CalendarVersion{CalendarEntry: entry, Revision: previous.Revision + 1, AvailableAt: at}
	_, err = tx.ExecContext(ctx, `INSERT INTO calendar_event VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, entry.Key, entry.Source, version.Revision, entry.Title, entry.Category, entry.URL, entry.TimeZone, entry.LocalDate, entry.ScheduledAt, entry.Prior, entry.Forecast, entry.Actual, entry.Importance, asset, entry.Cancelled, at)
	return version, err
}

func (store *Store) SaveCalendarManual(ctx context.Context, entry news.CalendarEntry, expected int, at int64) (CalendarVersion, error) {
	entry.Source = "manual"
	if expected < 0 {
		return CalendarVersion{}, ErrConflict
	}
	if err := entry.Validate(); err != nil {
		return CalendarVersion{}, err
	}
	var saved CalendarVersion
	err := transact(ctx, store.db, func(tx *sql.Tx) error {
		var err error
		saved, err = saveCalendar(ctx, tx, entry, expected, at)
		return err
	})
	return saved, err
}

func (store *Store) SaveCalendarSource(ctx context.Context, source news.Source, entries []news.CalendarEntry) error {
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		for _, entry := range entries {
			if err := entry.Validate(); err != nil {
				return err
			}
			if _, err := saveCalendar(ctx, tx, entry, -1, source.CheckedAt); err != nil {
				return err
			}
		}
		return saveSource(ctx, tx, source)
	})
}

func (store *Store) Calendar(ctx context.Context, asOf int64) ([]CalendarVersion, error) {
	return store.FilterCalendar(ctx, asOf, CalendarFilter{})
}

func (store *Store) CalendarEvent(ctx context.Context, source, key string, asOf int64) (CalendarVersion, error) {
	var event CalendarVersion
	err := scanCalendar(store.db.QueryRowContext(ctx, `SELECT `+calendarColumns+` FROM calendar_event
		WHERE (source,event_key)=(?,?) AND available_at<=? ORDER BY revision DESC LIMIT 1`, source, key, asOf), &event)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return event, err
}

type CalendarFilter struct {
	AssetID  int64
	Category string
	From, To int64
}

func (store *Store) FilterCalendar(ctx context.Context, asOf int64, filter CalendarFilter) ([]CalendarVersion, error) {
	defaultDate := ""
	if filter.From == 0 && filter.To == 0 {
		defaultDate = time.UnixMilli(asOf).UTC().Add(-7 * 24 * time.Hour).Format("2006-01-02")
	}
	rows, err := store.db.QueryContext(ctx, `SELECT `+calendarColumns+` FROM calendar_event e WHERE available_at<=?1 AND revision=(
		SELECT MAX(next.revision) FROM calendar_event next WHERE next.source=e.source AND next.event_key=e.event_key AND next.available_at<=?1)
		AND (?2='' OR local_date>=?2) AND (?3=0 OR asset_id=?3) AND (?4='' OR category=?4)
		AND (?5=0 AND ?6=0 OR scheduled_at>0 AND (?5=0 OR scheduled_at>=?5) AND (?6=0 OR scheduled_at<?6))
		ORDER BY local_date,scheduled_at,source,event_key LIMIT 120`, asOf, defaultDate, filter.AssetID, filter.Category, filter.From, filter.To)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]CalendarVersion, 0)
	for rows.Next() {
		var entry CalendarVersion
		if err := scanCalendar(rows, &entry); err != nil {
			return nil, err
		}
		result = append(result, entry)
	}
	return result, rows.Err()
}

func (store *Store) EmitCalendarReminders(ctx context.Context, now int64) error {
	const minute = int64(time.Minute / time.Millisecond)
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `WITH offsets(minutes) AS (VALUES(-1440),(-60),(-15),(0),(5),(60),(1440)), candidates AS (
			SELECT e.*,o.minutes AS offset_minutes,e.scheduled_at+o.minutes*? AS due_at
			FROM calendar_event e CROSS JOIN offsets o WHERE e.scheduled_at BETWEEN ? AND ? AND e.cancelled=0 AND e.importance>=2
			AND e.revision=(SELECT MAX(n.revision) FROM calendar_event n WHERE n.source=e.source AND n.event_key=e.event_key AND n.available_at<=?)
		) INSERT INTO calendar_reminder(source,event_key,revision,offset_minutes,due_at,emitted_at)
		SELECT c.source,c.event_key,c.revision,c.offset_minutes,c.due_at,? FROM candidates c
		WHERE c.due_at>? AND c.due_at<=? AND c.due_at>=c.available_at AND NOT EXISTS (
			SELECT 1 FROM calendar_reminder old WHERE old.source=c.source AND old.event_key=c.event_key AND old.offset_minutes=c.offset_minutes AND old.due_at=c.due_at
		) ON CONFLICT DO NOTHING`, minute, now-1450*minute, now+1440*minute, now, now, now-2*minute, now)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM monitor_demand AS m WHERE m.source='calendar' AND NOT EXISTS(
			SELECT 1 FROM calendar_reminder r JOIN calendar_event e ON (e.source,e.event_key,e.revision)=(r.source,r.event_key,r.revision)
			WHERE e.asset_id=m.asset_id AND r.offset_minutes IN (-15,0) AND r.emitted_at>? AND EXISTS(
				SELECT 1 FROM calendar_event active WHERE active.source=e.source AND active.event_key=e.event_key AND active.cancelled=0
				AND active.scheduled_at=e.scheduled_at AND active.asset_id=e.asset_id AND active.revision=(
					SELECT MAX(n.revision) FROM calendar_event n WHERE n.source=e.source AND n.event_key=e.event_key AND n.available_at<=?)))`, now-60*minute, now)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO monitor_demand(asset_id,source,level,requested_at,expires_at)
			SELECT e.asset_id,'calendar',3,?,? FROM calendar_reminder r JOIN calendar_event e ON (e.source,e.event_key,e.revision)=(r.source,r.event_key,r.revision)
			WHERE r.emitted_at=? AND r.offset_minutes IN (-15,0) AND e.asset_id IS NOT NULL GROUP BY e.asset_id
			ON CONFLICT(asset_id,source) DO UPDATE SET expires_at=excluded.expires_at WHERE monitor_demand.expires_at<excluded.expires_at`, now, now+60*minute, now)
		return err
	})
}

type CalendarReminder struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Offset     int    `json:"offset_minutes"`
	DueAt      int64  `json:"due_at"`
	Superseded bool   `json:"superseded"`
}

func (store *Store) CalendarReminders(ctx context.Context) ([]CalendarReminder, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT r.id,e.title,r.offset_minutes,r.due_at,EXISTS(
		SELECT 1 FROM calendar_event n WHERE n.source=e.source AND n.event_key=e.event_key AND n.revision>e.revision AND (n.scheduled_at<>e.scheduled_at OR n.cancelled=1))
		FROM calendar_reminder r JOIN calendar_event e ON (e.source,e.event_key,e.revision)=(r.source,r.event_key,r.revision) ORDER BY r.id DESC LIMIT 30`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]CalendarReminder, 0)
	for rows.Next() {
		var row CalendarReminder
		if err := rows.Scan(&row.ID, &row.Title, &row.Offset, &row.DueAt, &row.Superseded); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}
