package app

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"talon/internal/storage"
	"talon/internal/strategy"
)

func registerStrategyVersionActions(mux *http.ServeMux, store *storage.Store) {
	mux.HandleFunc("POST /api/v1/strategies/{id}/versions", func(w http.ResponseWriter, r *http.Request) {
		id, ok := versionActionID(w, r)
		if !ok {
			return
		}
		var payload struct {
			Name         string         `json:"name"`
			Definition   *strategy.Tree `json:"definition"`
			BaseRevision int            `json:"base_revision"`
		}
		if !readVersionAction(w, r, &payload) {
			return
		}
		if payload.Definition == nil || payload.BaseRevision <= 0 || payload.Name != "" && !storage.ValidRuleName(payload.Name) {
			apiError(w, 422, "invalid_strategy_change", "需提供策略定义及当前修订号")
			return
		}
		if err := strategy.Validate(*payload.Definition); err != nil {
			apiError(w, 422, "invalid_strategy", err.Error())
			return
		}
		result, err := store.ChangeStrategy(r.Context(), id, storage.RuleChange{Name: payload.Name, Tree: payload.Definition, Revision: payload.BaseRevision}, time.Now().UnixMilli())
		if err != nil {
			strategyError(w, err)
			return
		}
		writeJSON(w, 201, result)
	})
	mux.HandleFunc("POST /api/v1/strategies/{id}/preview", func(w http.ResponseWriter, r *http.Request) {
		id, ok := versionActionID(w, r)
		if !ok {
			return
		}
		var payload struct {
			Version int      `json:"version"`
			IDs     []string `json:"instrument_ids"`
			AsOf    int64    `json:"as_of"`
		}
		if !readVersionAction(w, r, &payload) {
			return
		}
		if payload.Version <= 0 || len(payload.IDs) > 20 {
			apiError(w, 422, "invalid_saved_preview", "需指定已保存版本，每批最多 20 个交易对")
			return
		}
		version, err := store.StrategyVersion(r.Context(), id, payload.Version)
		if err != nil {
			strategyError(w, err)
			return
		}
		writeStrategyPreview(w, r, store, version.Tree, payload.IDs, payload.AsOf, &version)
	})
	mux.HandleFunc("POST /api/v1/strategies/{id}/activate", func(w http.ResponseWriter, r *http.Request) {
		id, ok := versionActionID(w, r)
		if !ok {
			return
		}
		var payload struct {
			Version   int    `json:"version"`
			Revision  int    `json:"revision"`
			Mode      string `json:"mode"`
			Confirmed bool   `json:"confirmed"`
		}
		if !readVersionAction(w, r, &payload) {
			return
		}
		state := "observation"
		if payload.Mode == "strict" {
			state = "enabled"
		}
		if payload.Version <= 0 || payload.Revision <= 0 || payload.Mode != "observation" && payload.Mode != "strict" || state == "enabled" && !payload.Confirmed {
			apiError(w, 422, "invalid_strategy_activation", "需明确选择版本、修订和运行模式，正式启用须确认")
			return
		}
		result, err := store.ChangeStrategy(r.Context(), id, storage.RuleChange{Revision: payload.Revision, ExpectedVersion: payload.Version, State: state}, time.Now().UnixMilli())
		if err != nil {
			strategyError(w, err)
			return
		}
		writeJSON(w, 200, result)
	})
}

func versionActionID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		apiError(w, 400, "invalid_strategy_id", "策略标识无效")
		return 0, false
	}
	return id, true
}

func readVersionAction(w http.ResponseWriter, r *http.Request, payload any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(payload); err != nil || decoder.Decode(new(any)) != io.EOF {
		apiError(w, 400, "invalid_strategy_payload", "请求内容无效")
		return false
	}
	return true
}
