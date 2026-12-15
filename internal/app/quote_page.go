package app

import (
	"cmp"
	"crypto/rand"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"talon/internal/market"
	"talon/internal/storage"
)

const (
	quoteSnapshotTTL      = 30 * time.Second
	quoteSnapshotCapacity = 8
	quoteSnapshotMaxRows  = 4096
)

type quoteCoverage struct {
	Valid    int `json:"valid"`
	Expected int `json:"expected"`
}

type quotePage struct {
	Data       []market.Quote     `json:"data"`
	Next       *string            `json:"next_cursor"`
	AsOf       int64              `json:"as_of"`
	Source     market.SourceState `json:"source"`
	Coverage   quoteCoverage      `json:"coverage"`
	SnapshotID string             `json:"snapshot_id,omitempty"`
}

type quoteSnapshot struct {
	id      string
	filter  storage.CatalogFilter
	sort    string
	limit   int
	at      time.Time
	source  market.SourceState
	entries []*market.Quote
}

type quoteRank struct {
	quote *market.Quote
	value *big.Rat
}

type quoteSnapshots struct {
	mu      sync.Mutex
	entries []*quoteSnapshot
}

func priceSort(sort string) bool {
	switch sort {
	case "id", "last_asc", "last_desc", "change_24h_asc", "change_24h_desc", "quote_volume_asc", "quote_volume_desc":
		return true
	}
	return false
}

func newQuotePageHandler(store *storage.Store, quotes *market.Quotes, clock func() time.Time) http.Handler {
	var snapshots quoteSnapshots
	builders := make(chan struct{}, 2)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		params := r.URL.Query()
		filter, ok := catalogFilterParams(w, params)
		if !ok {
			return
		}
		if !validKind(filter.Kind) {
			apiError(w, 400, "invalid_kind", "请选择现货或 USDT 永续")
			return
		}
		if raw := params.Get("ids"); raw != "" {
			if filter.Status != "" || filter.Search != "" || strings.Count(raw, ",") >= 100 {
				apiError(w, 400, "invalid_quote_ids", "最多查询 100 个交易对，ids 不与目录筛选混用")
				return
			}
			for token := range strings.SplitSeq(raw, ",") {
				id, err := strconv.ParseInt(token, 10, 64)
				if err != nil || id <= 0 {
					apiError(w, 400, "invalid_quote_ids", "交易对 ID 必须为正整数")
					return
				}
				filter.InstrumentIDs = append(filter.InstrumentIDs, id)
			}
			slices.Sort(filter.InstrumentIDs)
			filter.InstrumentIDs = slices.Compact(filter.InstrumentIDs)
		}
		sort := params.Get("sort")
		cursor := params.Get("cursor")
		if sort == "" {
			limit, after, err := pageParams(params.Get("limit"), cursor)
			if err != nil {
				apiError(w, 400, "invalid_page", "分页参数无效")
				return
			}
			instruments, err := store.FilteredInstruments(r.Context(), filter, after, limit+1)
			if err != nil {
				apiError(w, 500, "quote_read_failed", "读取行情失败")
				return
			}
			var next *string
			if len(instruments) > limit {
				instruments = instruments[:limit]
				next = &instruments[limit-1].ID
			}
			rows, source, now := quotes.Capture(filter.Kind, instruments, clock)
			writeJSON(w, 200, quotePage{Data: rows, Next: next, AsOf: now.UnixMilli(), Source: source, Coverage: calculateQuoteCoverage(rows, len(instruments))})
			return
		}
		limit, _, err := pageParams(params.Get("limit"), "")
		if !priceSort(sort) || err != nil {
			apiError(w, 400, "invalid_quote_sort_page", "行情排序或分页参数无效")
			return
		}
		if cursor != "" {
			id, offset, ok := parseQuoteCursor(cursor)
			if !ok {
				apiError(w, 400, "invalid_quote_cursor", "行情快照游标无效")
				return
			}
			snapshot := snapshots.find(id, clock())
			if snapshot == nil || !snapshot.matches(filter, sort, limit) {
				apiError(w, 409, "quote_snapshot_unavailable", "行情快照已失效或查询已变更，请重新查询第一页")
				return
			}
			if offset >= len(snapshot.entries) || offset%limit != 0 {
				apiError(w, 400, "invalid_quote_cursor", "行情快照分页位置无效")
				return
			}
			writeJSON(w, 200, snapshot.page(offset))
			return
		}
		select {
		case builders <- struct{}{}:
			defer func() { <-builders }()
		default:
			apiError(w, 429, "quote_snapshot_busy", "行情快照正在生成，请稍后重试")
			return
		}
		instruments, err := store.FilteredInstruments(r.Context(), filter, 0, quoteSnapshotMaxRows+1)
		if err != nil {
			apiError(w, 500, "quote_read_failed", "读取行情失败")
			return
		}
		if len(instruments) > quoteSnapshotMaxRows {
			apiError(w, 422, "quote_snapshot_limit", "交易对数量超过快照上限，请缩小筛选范围")
			return
		}
		rows, source, now := quotes.Capture(filter.Kind, instruments, clock)
		snapshot := &quoteSnapshot{
			id: rand.Text(), filter: filter, sort: sort, limit: limit, at: now, source: source,
			entries: sortedQuoteEntries(instruments, rows, sort),
		}
		if len(snapshot.entries) > limit {
			snapshots.put(snapshot)
		}
		writeJSON(w, 200, snapshot.page(0))
	})
}

func parseQuoteCursor(cursor string) (string, int, bool) {
	id, rawOffset, separated := strings.Cut(cursor, ".")
	offset, err := strconv.Atoi(rawOffset)
	return id, offset, separated && len(id) >= 26 && len(id) <= 64 && err == nil && offset > 0
}

func (snapshot *quoteSnapshot) matches(filter storage.CatalogFilter, sort string, limit int) bool {
	return snapshot.sort == sort && snapshot.limit == limit && snapshot.filter.Kind == filter.Kind &&
		snapshot.filter.Status == filter.Status && snapshot.filter.Search == filter.Search &&
		slices.Equal(snapshot.filter.InstrumentIDs, filter.InstrumentIDs)
}

func (snapshots *quoteSnapshots) put(snapshot *quoteSnapshot) {
	snapshots.mu.Lock()
	defer snapshots.mu.Unlock()
	if len(snapshots.entries) == quoteSnapshotCapacity {
		snapshots.entries = slices.Delete(snapshots.entries, 0, 1)
	}
	snapshots.entries = append(snapshots.entries, snapshot)
}

func (snapshots *quoteSnapshots) find(id string, now time.Time) *quoteSnapshot {
	snapshots.mu.Lock()
	defer snapshots.mu.Unlock()
	snapshots.entries = slices.DeleteFunc(snapshots.entries, func(snapshot *quoteSnapshot) bool {
		return !now.Before(snapshot.at.Add(quoteSnapshotTTL))
	})
	for _, snapshot := range snapshots.entries {
		if snapshot.id == id {
			return snapshot
		}
	}
	return nil
}

func sortedQuoteEntries(instruments []market.Instrument, rows []market.Quote, sort string) []*market.Quote {
	byID := make(map[string]*market.Quote, len(rows))
	for index := range rows {
		byID[rows[index].InstrumentID] = &rows[index]
	}
	entries := make([]quoteRank, len(instruments))
	field, order := sort, ""
	if boundary := strings.LastIndexByte(sort, '_'); boundary >= 0 {
		field, order = sort[:boundary], sort[boundary+1:]
	}
	for index, instrument := range instruments {
		row := byID[instrument.ID]
		entries[index].quote = row
		if row != nil && row.Quality == "OK" && field != "id" {
			text := row.Last
			switch field {
			case "change_24h":
				text = row.Change24h
			case "quote_volume":
				text = row.QuoteVolume
			}
			entries[index].value, _ = new(big.Rat).SetString(text)
		}
	}
	if field != "id" {
		slices.SortStableFunc(entries, func(left, right quoteRank) int {
			if left.value == nil || right.value == nil {
				return cmp.Compare(missingQuoteRank(left), missingQuoteRank(right))
			}
			if order == "desc" {
				return right.value.Cmp(left.value)
			}
			return left.value.Cmp(right.value)
		})
	}
	result := make([]*market.Quote, len(entries))
	for index, entry := range entries {
		result[index] = entry.quote
	}
	return result
}

func missingQuoteRank(rank quoteRank) int {
	if rank.value == nil {
		return 1
	}
	return 0
}

func (snapshot *quoteSnapshot) page(offset int) quotePage {
	end := min(offset+snapshot.limit, len(snapshot.entries))
	rows := make([]market.Quote, 0, end-offset)
	for _, entry := range snapshot.entries[offset:end] {
		if entry != nil {
			rows = append(rows, *entry)
		}
	}
	var next *string
	if end < len(snapshot.entries) {
		cursor := snapshot.id + "." + strconv.Itoa(end)
		next = &cursor
	}
	return quotePage{Data: rows, Next: next, AsOf: snapshot.at.UnixMilli(), Source: snapshot.source, Coverage: calculateQuoteCoverage(rows, end-offset), SnapshotID: snapshot.id}
}

func calculateQuoteCoverage(rows []market.Quote, expected int) quoteCoverage {
	coverage := quoteCoverage{Expected: expected}
	for _, row := range rows {
		if row.Quality == "OK" {
			coverage.Valid++
		}
	}
	return coverage
}
