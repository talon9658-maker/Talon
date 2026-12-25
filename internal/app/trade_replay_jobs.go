package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"talon/internal/exchange/binance"
	"talon/internal/ingest"
	"talon/internal/market"
	"talon/internal/storage"
)

func replayRange(now time.Time) (from, to int64) {
	to = now.UTC().Truncate(24 * time.Hour).UnixMilli()
	return to - 30*storage.TradeReplayDay, to
}

func registerTradeReplayJobs(mux *http.ServeMux, store *storage.Store, online bool, control *ingest.MarketControl) {
	mux.HandleFunc("GET /api/v1/jobs", func(w http.ResponseWriter, r *http.Request) {
		bars, err := store.ListBarBackfills(r.Context())
		if err != nil {
			writeBackfillJobError(w, err)
			return
		}
		trades, err := store.ListTradeReplays(r.Context(), 0)
		if err != nil {
			writeBackfillJobError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"bars": bars, "trades": trades, "spot_enabled": online && control.Enabled(market.Spot)})
	})
	mux.HandleFunc("GET /api/v1/jobs/trade-replay/preview", func(w http.ResponseWriter, r *http.Request) {
		instrument, err := strconv.ParseInt(r.URL.Query().Get("instrument_id"), 10, 64)
		if err != nil || instrument <= 0 {
			apiError(w, 400, "invalid_instrument", "请选择有效现货交易对")
			return
		}
		if _, _, err := store.SpotReplayTarget(r.Context(), instrument); err != nil {
			writeBackfillJobError(w, err)
			return
		}
		now := time.Now()
		from, to := replayRange(now)
		nextHour := now.Truncate(time.Hour).UnixMilli()
		rows, err := store.RadarHours(r.Context(), instrument, nextHour-30*24*market.RadarHour, nextHour-market.RadarHour, now.UnixMilli())
		if err != nil {
			writeBackfillJobError(w, err)
			return
		}
		flow, profile, _ := storage.ReplayCoverage(rows)
		jobs, err := store.ListTradeReplays(r.Context(), instrument)
		if err != nil {
			writeBackfillJobError(w, err)
			return
		}
		var latest *storage.TradeReplayJob
		if len(jobs) > 0 {
			latest = &jobs[0]
		}
		writeJSON(w, 200, map[string]any{"from": from, "to": to, "enabled": online && control.Enabled(market.Spot), "flow_hours": flow,
			"profile_hours": profile, "minimum_hours": market.RadarHistoryHours * 9 / 10, "job": latest})
	})
	mux.HandleFunc("POST /api/v1/jobs/trade-replay", func(w http.ResponseWriter, r *http.Request) {
		if !online || !control.Enabled(market.Spot) {
			apiError(w, 503, "market_paused", "现货采集已暂停")
			return
		}
		var input struct {
			InstrumentID string `json:"instrument_id"`
			To           int64  `json:"to"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
			apiError(w, 400, "invalid_trade_replay", "请选择有效现货交易对和日期")
			return
		}
		instrument, err := strconv.ParseInt(input.InstrumentID, 10, 64)
		if err != nil || instrument <= 0 {
			apiError(w, 400, "invalid_instrument", "请选择有效现货交易对")
			return
		}
		now := time.Now()
		from, to := replayRange(now)
		if input.To != to {
			apiError(w, 409, "trade_replay_range_changed", "归档日期范围已更新，请重新确认")
			return
		}
		if _, _, err := store.SpotReplayTarget(r.Context(), instrument); err != nil {
			writeBackfillJobError(w, err)
			return
		}
		job, err := store.EnqueueTradeReplay(r.Context(), instrument, from, to, now.UnixMilli())
		if err != nil {
			writeBackfillJobError(w, err)
			return
		}
		writeJSON(w, 202, map[string]any{"job_id": job.ID, "data": job})
	})
	mux.HandleFunc("POST /api/v1/jobs/trade-replay/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(w, 400, "invalid_job_id", "任务标识无效")
			return
		}
		job, err := store.CancelTradeReplay(r.Context(), id, time.Now().UnixMilli())
		if err != nil {
			writeBackfillJobError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"data": job})
	})
}

func runTradeReplayJobs(ctx context.Context, store *storage.Store, logger *slog.Logger, control *ingest.MarketControl) {
	archive := binance.TradeArchive{HTTP: &http.Client{Timeout: 4 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	archive.CheckSize = func(ctx context.Context, size int64) error {
		usage, err := store.StorageUse(ctx)
		if err != nil {
			return err
		}
		if usage.Total+size >= usage.Budget*90/100 || usage.Available < uint64(usage.Reserve+size) {
			return errReplayStoragePaused
		}
		return nil
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	recovering := true
	for ctx.Err() == nil {
		var err error
		if archive.TempDir == "" {
			archive.TempDir, err = store.TradeReplayTempDir()
		}
		if err == nil && recovering {
			err = store.RecoverTradeReplays(ctx)
			recovering = err != nil
		}
		if err == nil && control.Enabled(market.Spot) {
			err = processTradeReplayDay(ctx, store, control, archive)
		}
		if err != nil && !errors.Is(err, storage.ErrNotFound) && ctx.Err() == nil {
			logger.Warn("历史成交回放任务处理失败", "error", err)
			recovering = true
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

type tradeDayArchive interface {
	Read(context.Context, string, time.Time, func() error, func(market.Trade) error) error
}

func processTradeReplayDay(ctx context.Context, store *storage.Store, control *ingest.MarketControl, archive tradeDayArchive) error {
	job, err := store.ClaimTradeReplay(ctx, time.Now().UnixMilli())
	if err != nil {
		return err
	}
	session, stop, enabled := control.Session(ctx, market.Spot)
	if !enabled {
		return store.DeferTradeReplay(ctx, job, "market_paused", time.Now().UnixMilli(), false)
	}
	defer stop()
	operation, cancel := context.WithTimeout(session, 12*time.Minute)
	defer cancel()
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-operation.Done():
				return
			case <-ticker.C:
				if running, err := store.TradeReplayRunning(operation, job); err == nil && !running {
					cancel()
					return
				}
			}
		}
	}()
	err = replayTradeDay(operation, store, archive, job)
	if err == nil || errors.Is(err, storage.ErrNotFound) || ctx.Err() != nil {
		return err
	}
	now := time.Now()
	switch {
	case session.Err() != nil:
		return store.DeferTradeReplay(ctx, job, "market_paused", now.UnixMilli(), false)
	case errors.Is(err, errReplayStoragePaused):
		return store.DeferTradeReplay(ctx, job, "history_paused", now.Add(time.Minute).UnixMilli(), false)
	}
	code := "archive_unavailable"
	if errors.Is(err, binance.ErrTradeArchiveInvalid) {
		code = "archive_invalid"
	}
	var retryAt int64
	if job.Failures < 2 {
		retryAt = now.Add(time.Minute).UnixMilli()
	}
	return store.DeferTradeReplay(ctx, job, code, retryAt, true)
}

var errReplayStoragePaused = errors.New("storage history collection paused")

func replayTradeDay(ctx context.Context, store *storage.Store, archive tradeDayArchive, job storage.TradeReplayJob) error {
	id, err := strconv.ParseInt(job.InstrumentID, 10, 64)
	if err != nil {
		return err
	}
	next := job.Next + storage.TradeReplayDay
	existing, err := store.RadarHours(ctx, id, job.Next, next, time.Now().UnixMilli())
	if err != nil {
		return err
	}
	if _, _, full := storage.ReplayCoverage(existing); full == 24 {
		return store.FinishTradeReplayDay(ctx, job, nil, nil, "")
	}
	checkStorage := func() error {
		if ok, err := store.OptionalHistoryAllowed(ctx); err != nil {
			return err
		} else if !ok {
			return errReplayStoragePaused
		}
		return nil
	}
	if err := checkStorage(); err != nil {
		return err
	}
	symbol, tick, err := store.SpotReplayTarget(ctx, id)
	if err != nil {
		return err
	}
	var previous []market.TradeAmountHour
	if job.Carry != "" {
		if err := json.Unmarshal([]byte(job.Carry), &previous); err != nil {
			return err
		}
	} else {
		start := job.Next - storage.TradeReplayDay
		if err := store.SetTradeReplayPhase(ctx, job, "preheating"); err != nil {
			return err
		}
		warmup := market.NewTradeReplay(tick, start, job.Next, nil)
		err = archive.Read(ctx, symbol, time.UnixMilli(start), func() error { return nil }, warmup.Push)
		if err == nil {
			_, previous = warmup.Finish()
		} else if !errors.Is(err, binance.ErrTradeArchiveMissing) {
			return err
		}
	}
	if err := store.SetTradeReplayPhase(ctx, job, "downloading"); err != nil {
		return err
	}
	replay := market.NewTradeReplay(tick, job.Next, next, previous)
	err = archive.Read(ctx, symbol, time.UnixMilli(job.Next), func() error { return store.SetTradeReplayPhase(ctx, job, "replaying") }, replay.Push)
	if errors.Is(err, binance.ErrTradeArchiveMissing) {
		return store.FinishTradeReplayDay(ctx, job, nil, nil, "archive_missing")
	}
	if err != nil {
		return err
	}
	rows, carry := replay.Finish()
	if err := checkStorage(); err != nil {
		return err
	}
	return store.FinishTradeReplayDay(ctx, job, rows, carry, "")
}
