package app

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"talon/internal/storage"
)

func registerStrategyTransfer(mux *http.ServeMux, store *storage.Store) {
	mux.HandleFunc("GET /api/v1/strategies/{id}/export", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(w, 400, "invalid_strategy_id", "策略标识无效")
			return
		}
		transfer, err := store.ExportStrategy(r.Context(), id)
		if err != nil {
			strategyTransferError(w, err)
			return
		}
		w.Header().Set("Content-Disposition", `attachment; filename="talon-strategy-`+strconv.FormatInt(id, 10)+`.json"`)
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 200, transfer)
	})
	mux.HandleFunc("POST /api/v1/strategies/import", func(w http.ResponseWriter, r *http.Request) {
		var transfer storage.StrategyTransfer
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&transfer); err != nil || decoder.Decode(new(any)) != io.EOF {
			apiError(w, 400, "invalid_strategy_file", "策略文件包含未知字段、无效 JSON 或超过 64 KiB")
			return
		}
		saved, err := store.ImportStrategy(r.Context(), transfer, time.Now().UnixMilli())
		if err != nil {
			strategyTransferError(w, err)
			return
		}
		writeJSON(w, 201, saved)
	})
}

func strategyTransferError(w http.ResponseWriter, err error) {
	if errors.Is(err, storage.ErrStrategyTransfer) {
		apiError(w, 422, "invalid_strategy_transfer", strings.TrimPrefix(err.Error(), storage.ErrStrategyTransfer.Error()+": "))
		return
	}
	strategyError(w, err)
}
