package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"time"

	"talon/internal/exchange/binance"
	"talon/internal/ingest"
	"talon/internal/market"
	"talon/internal/storage"
)

const asyncBackfillMaxBars = 7 * 24 * 60
const asyncBackfillPage = 500

var backfillRequestKey = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,128}$`)

func registerBarBackfillJobs(mux *http.ServeMux, store *storage.Store, marketEnabled bool, controls ...*ingest.MarketControl) {
	control := optionalMarketControl(controls)
	mux.HandleFunc("POST /api/v1/jobs", func(w http.ResponseWriter, r *http.Request) {
		if !marketEnabled {
			apiError(w, 503, "market_paused", "外部采集已暂停")
			return
		}
		var input struct {
			Kind         string `json:"kind"`
			InstrumentID string `json:"instrument_id"`
			Interval     string `json:"interval"`
			From         int64  `json:"from"`
			To           int64  `json:"to"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		key := r.Header.Get("Idempotency-Key")
		if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF || !backfillRequestKey.MatchString(key) {
			apiError(w, 400, "invalid_backfill_job", "请提供有效任务和 Idempotency-Key")
			return
		}
		id, err := strconv.ParseInt(input.InstrumentID, 10, 64)
		step := market.Interval(input.Interval).Milliseconds()
		now := time.Now().UnixMilli()
		if err != nil || id <= 0 || input.Kind != "bar_backfill" || step <= 0 || input.From <= 0 || input.To <= input.From ||
			input.From%step != 0 || input.To%step != 0 || input.To > now || (input.To-input.From)/step > asyncBackfillMaxBars {
			apiError(w, 422, "invalid_backfill_range", "仅接受已闭合 K 线区间，每个任务最多 10080 桶")
			return
		}
		kind, _, err := store.InstrumentTarget(r.Context(), id)
		if err != nil {
			writeBackfillJobError(w, err)
			return
		}
		if !control.Enabled(kind) {
			apiError(w, 503, "market_paused", "该市场采集已暂停")
			return
		}
		job, err := store.EnqueueBarBackfill(r.Context(), key, storage.BarBackfillRange{InstrumentID: id, Interval: input.Interval, From: input.From, To: input.To}, now)
		if err != nil {
			writeBackfillJobError(w, err)
			return
		}
		w.Header().Set("Location", "/api/v1/jobs/"+job.ID)
		writeJSON(w, 202, map[string]any{"job_id": job.ID, "data": job})
	})
	read := func(cancel bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
			if err != nil || id <= 0 {
				apiError(w, 400, "invalid_job_id", "任务标识无效")
				return
			}
			var job storage.BarBackfillJob
			if cancel {
				job, err = store.CancelBarBackfill(r.Context(), id, time.Now().UnixMilli())
			} else {
				job, err = store.BarBackfillStatus(r.Context(), id)
			}
			if err != nil {
				writeBackfillJobError(w, err)
				return
			}
			writeJSON(w, 200, map[string]any{"data": job})
		}
	}
	mux.HandleFunc("GET /api/v1/jobs/{id}", read(false))
	mux.HandleFunc("POST /api/v1/jobs/{id}/cancel", read(true))
}

func writeBackfillJobError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, storage.ErrBackfillQueueFull):
		apiError(w, 429, "backfill_queue_full", "历史补采队列已满")
	case errors.Is(err, storage.ErrNotFound):
		apiError(w, 404, "backfill_target_not_found", "交易对或补采任务不存在")
	case errors.Is(err, storage.ErrConflict):
		apiError(w, 409, "job_key_conflict", "同一 Idempotency-Key 已绑定其他补采参数")
	default:
		apiError(w, 500, "backfill_job_failed", "补采任务操作失败")
	}
}

func runBarBackfillJobs(ctx context.Context, store *storage.Store, logger *slog.Logger, control *ingest.MarketControl) {
	client := &http.Client{Timeout: 10 * time.Second}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	recovered := false
	for ctx.Err() == nil {
		var err error
		if !recovered {
			err = store.RecoverBarBackfills(ctx)
			recovered = err == nil
		}
		if recovered {
			operation, cancel := context.WithTimeout(ctx, 15*time.Second)
			err = processBarBackfillJob(operation, store, client, time.Now(), store.OptionalHistoryAllowed, control)
			cancel()
		}
		if err != nil && ctx.Err() == nil && !errors.Is(err, storage.ErrNotFound) {
			logger.Warn("处理历史补采任务失败", "error", err)
			recovered = false
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func processBarBackfillJob(ctx context.Context, store *storage.Store, client *http.Client, now time.Time, allowed func(context.Context) (bool, error), controls ...*ingest.MarketControl) error {
	control := optionalMarketControl(controls)
	var paused []market.Kind
	for _, kind := range []market.Kind{market.Spot, market.Perpetual} {
		if !control.Enabled(kind) {
			paused = append(paused, kind)
		}
	}
	stamp := now.UnixMilli()
	job, err := store.ClaimBarBackfill(ctx, stamp, paused...)
	if err != nil {
		return err
	}
	instrument, _ := strconv.ParseInt(job.InstrumentID, 10, 64)
	kind, symbol, err := store.InstrumentTarget(ctx, instrument)
	if err != nil {
		return store.DeferBarBackfill(ctx, job, "instrument_unavailable", stamp, 0, true)
	}
	operation, stop, enabled := control.Session(ctx, kind)
	if !enabled {
		return store.DeferBarBackfill(ctx, job, "market_paused", stamp, stamp, false)
	}
	defer stop()
	parent := ctx
	ctx = operation
	deferSpace := func(err error) error {
		code := "history_paused"
		if err != nil {
			code = "history_check_failed"
		}
		return store.DeferBarBackfill(ctx, job, code, stamp, now.Add(time.Minute).UnixMilli(), false)
	}
	if ok, err := allowed(ctx); err != nil || !ok {
		return deferSpace(err)
	}
	step := market.Interval(job.Interval).Milliseconds()
	end := min(job.To, job.Next+asyncBackfillPage*step)
	readPage := func() ([]market.Gap, error) {
		rows, err := store.Bars(ctx, instrument, step, job.Next, end)
		return market.MissingBars(rows, job.Next, end, step, time.Now().UnixMilli()), err
	}
	gaps, err := readPage()
	if err != nil {
		return store.DeferBarBackfill(ctx, job, "bar_read_failed", stamp, 0, true)
	}
	if len(gaps) > 0 {
		source := binance.Client{HTTP: client, Endpoint: binance.PublicEndpoint(kind)}
		left, right := gaps[0].From, gaps[len(gaps)-1].To
		rows, err := source.Bars(ctx, symbol, job.Interval, left, right, int((right-left)/step))
		if err != nil {
			if ctx.Err() != nil {
				if parent.Err() == nil {
					return store.DeferBarBackfill(parent, job, "market_paused", stamp, stamp, false)
				}
				return ctx.Err()
			}
			delay := time.Minute
			code := "bar_source_failed"
			var upstream *binance.HTTPError
			if errors.As(err, &upstream) {
				restricted := upstream.Status == 403 || upstream.Status == 451
				delay = max(delay, upstream.RetryAt.Sub(now))
				if restricted || upstream.Status == 418 || upstream.Status == 429 {
					if restricted {
						delay = max(delay, 15*time.Minute)
					}
					if err := store.DeferBarBackfillSource(ctx, kind, now.Add(delay).UnixMilli()); err != nil {
						return err
					}
				}
				if restricted {
					return store.DeferBarBackfill(ctx, job, "bar_source_restricted", stamp, 0, true)
				}
			}
			retryAt := int64(0)
			if job.Failures < 2 {
				retryAt = now.Add(delay).UnixMilli()
			}
			return store.DeferBarBackfill(ctx, job, code, stamp, retryAt, true)
		}
		if ok, err := allowed(ctx); err != nil || !ok {
			return deferSpace(err)
		}
		var missingRows []market.Bar
		gapIndex := 0
		slices.SortFunc(rows, func(left, right market.Bar) int {
			return cmp.Compare(left.OpenAt, right.OpenAt)
		})
		for _, bar := range rows {
			for gapIndex < len(gaps) && bar.OpenAt >= gaps[gapIndex].To {
				gapIndex++
			}
			if bar.Closed && gapIndex < len(gaps) && bar.OpenAt >= gaps[gapIndex].From {
				missingRows = append(missingRows, bar)
			}
		}
		if err := store.SaveBarBackfillPage(ctx, job, instrument, step, missingRows); err != nil {
			return store.DeferBarBackfill(ctx, job, "bar_write_failed", stamp, 0, true)
		}
		if gaps, err = readPage(); err != nil {
			return store.DeferBarBackfill(ctx, job, "bar_read_failed", stamp, 0, true)
		}
	}
	missing := 0
	for _, gap := range gaps {
		missing += int((gap.To - gap.From) / step)
	}
	return store.AdvanceBarBackfill(ctx, job, end, missing, time.Now().UnixMilli())
}
