package app

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"talon/internal/market"
	"talon/internal/storage"
)

const depthImportLimit = 24 << 20
const depthMinimumHours = market.RadarHistoryHours * 9 / 10

func registerDepthHistory(mux *http.ServeMux, store *storage.Store) {
	imports := make(chan struct{}, 1)
	mux.HandleFunc("POST /api/v1/depth/history/import", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		id, err := strconv.ParseInt(query.Get("instrument_id"), 10, 64)
		source := strings.TrimSpace(query.Get("source"))
		if err != nil || id <= 0 || !utf8.ValidString(source) || len(source) == 0 || len(source) > 160 || strings.IndexFunc(source, unicode.IsControl) >= 0 {
			apiError(w, 400, "invalid_depth_import", "请选择现货交易对并填写数据来源名称（最多 160 字节）")
			return
		}
		if content, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); content != "text/csv" {
			apiError(w, 415, "invalid_depth_format", "请使用 UTF-8 CSV 文件")
			return
		}
		if r.ContentLength > depthImportLimit {
			apiError(w, 413, "depth_import_too_large", "文件超过 24 MiB，请按日期拆分后导入")
			return
		}
		select {
		case imports <- struct{}{}:
			defer func() { <-imports }()
		default:
			apiError(w, 429, "depth_import_busy", "已有盘口历史正在导入")
			return
		}
		ctx := r.Context()
		symbol, _, err := store.SpotReplayTarget(ctx, id)
		if err != nil {
			writeBackfillJobError(w, err)
			return
		}
		if allowed, err := store.OptionalHistoryAllowed(ctx); err != nil || !allowed {
			apiError(w, 507, "history_paused", "存储空间保护已暂停历史补采")
			return
		}
		samples, err := readDepthHistory(http.MaxBytesReader(w, r.Body, depthImportLimit), symbol, time.Now())
		if err != nil {
			var limit *http.MaxBytesError
			if errors.As(err, &limit) {
				apiError(w, 413, "depth_import_too_large", "文件超过 24 MiB，请按日期拆分后导入")
				return
			}
			apiError(w, 400, "invalid_depth_csv", err.Error())
			return
		}
		added, covered, err := store.ImportDepthHours(ctx, id, source, time.Now(), samples)
		if err != nil {
			writeBackfillJobError(w, err)
			return
		}
		writeJSON(w, 200, map[string]int{"valid_hours": len(samples), "added_hours": added, "covered_hours": covered, "minimum_hours": depthMinimumHours})
	})
}

func readDepthHistory(input io.Reader, symbol string, now time.Time) ([]storage.DepthHourSample, error) {
	reader := csv.NewReader(input)
	reader.ReuseRecord = true
	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("读取 CSV 表头失败: %w", err)
	}
	header[0] = strings.TrimPrefix(header[0], "\uFEFF")
	if !slices.Equal(header, []string{"venue", "market", "symbol", "observed_at_ms", "covered", "bid_1pct_usdt"}) {
		return nil, errors.New("CSV 表头不匹配，请参照盘口补采格式")
	}
	to := now.Truncate(time.Hour).UnixMilli()
	from := to - market.RadarHistoryHours*market.RadarHour
	var series market.DepthSeries
	bands := []market.DepthBand{{BasisPoints: 100}}
	view := market.DepthView{Bands: bands}
	var last, savedHour int64
	samples := make([]storage.DepthHourSample, 0, market.RadarHistoryHours)
	for {
		row, err := reader.Read()
		if errors.Is(err, io.EOF) {
			return samples, nil
		}
		if err != nil {
			return nil, fmt.Errorf("读取 CSV 数据失败: %w", err)
		}
		line, _ := reader.FieldPos(0)
		if row[0] != "binance" || row[1] != "SPOT" || row[2] != symbol {
			return nil, fmt.Errorf("第 %d 行不是 Binance %s 现货", line, symbol)
		}
		at, err := strconv.ParseInt(row[3], 10, 64)
		if err != nil || at <= last || at > now.UnixMilli() {
			return nil, fmt.Errorf("第 %d 行时间无效，请按 UTC 毫秒时间升序排列，时间不可重复或晚于当前时刻", line)
		}
		last = at
		if row[4] == "false" && row[5] == "" {
			series.Reset(at)
			continue
		}
		amount, err := strconv.ParseFloat(row[5], 64)
		if row[4] != "true" || err != nil || amount < 0 || math.IsNaN(amount) || math.IsInf(amount, 0) {
			return nil, fmt.Errorf("第 %d 行的覆盖状态或买盘金额无效", line)
		}
		if at < from-300000 || at >= to || at-series.Last() < 1000 {
			continue
		}
		hour := at - at%market.RadarHour
		// The live collector keeps the first valid statistic each hour. After that
		// only the final five minutes can affect the next hour's first statistic.
		if hour == savedHour && at-hour < market.RadarHour-300000 {
			continue
		}
		bands[0].Bid, bands[0].BidDrop5m = &amount, nil
		view.AvailableAt = at
		series.Record(&view)
		if change := bands[0].BidDrop5m; change != nil && hour >= from && hour != savedHour && !math.IsInf(*change, 0) {
			samples = append(samples, storage.DepthHourSample{ObservedAt: at, BidDrop: -*change})
			savedHour = hour
		}
	}
}
