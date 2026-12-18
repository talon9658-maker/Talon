package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"talon/internal/market"
	"talon/internal/storage"
	"talon/internal/strategy"
	"time"
)

func registerStrategy(mux *http.ServeMux, store *storage.Store) {
	registerStrategyTransfer(mux, store)
	registerStrategyAlerts(mux, store)
	registerStrategyTrackBackfills(mux, store)
	mux.HandleFunc("GET /api/v1/strategy-indicators", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"data": strategy.IndicatorSignatures()})
	})
	registerStrategyReview(mux, store)
	registerStrategyVersionActions(mux, store)
	mux.HandleFunc("PUT /api/v1/strategies/{id}/mute/{minutes}", func(w http.ResponseWriter, r *http.Request) {
		id, idErr := strconv.ParseInt(r.PathValue("id"), 10, 64)
		minutes, minutesErr := strconv.ParseInt(r.PathValue("minutes"), 10, 64)
		if idErr != nil || minutesErr != nil || id <= 0 || minutes < 0 || minutes > 1440 {
			apiError(w, 400, "invalid_mute", "静默时间应为 0 到 1440 分钟")
			return
		}
		var until int64
		if minutes > 0 {
			until = time.Now().Add(time.Duration(minutes) * time.Minute).UnixMilli()
		}
		if err := store.SetStrategyMute(r.Context(), id, until); err != nil {
			strategyError(w, err)
			return
		}
		writeJSON(w, 200, map[string]int64{"muted_until": until})
	})
	mux.HandleFunc("GET /api/v1/strategy-signals/{id}/tracks", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(w, 400, "invalid_signal_id", "信号标识无效")
			return
		}
		rows, err := store.StrategyTracks(r.Context(), id)
		if err != nil {
			strategyError(w, err)
			return
		}
		if len(rows) == 0 {
			if _, err := store.StrategySignal(r.Context(), id, time.Now().UnixMilli()); err != nil {
				strategyError(w, err)
				return
			}
		}
		writeJSON(w, 200, map[string]any{"data": rows})
	})
	mux.HandleFunc("GET /api/v1/strategy-templates", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"data": strategy.Templates()})
	})
	mux.HandleFunc("GET /api/v1/strategies", func(w http.ResponseWriter, r *http.Request) {
		rows, err := store.StrategyRules(r.Context(), false)
		if err != nil {
			strategyError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"data": rows})
	})
	mux.HandleFunc("GET /api/v1/strategies/{id}/versions", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(w, 400, "invalid_strategy_id", "策略标识无效")
			return
		}
		rows, err := store.StrategyVersions(r.Context(), id)
		if err != nil {
			strategyError(w, err)
			return
		}
		if len(rows) == 0 {
			strategyError(w, storage.ErrNotFound)
			return
		}
		writeJSON(w, 200, map[string]any{"data": rows})
	})
	mux.HandleFunc("POST /api/v1/strategies", func(w http.ResponseWriter, r *http.Request) { changeStrategy(w, r, store, 0) })
	mux.HandleFunc("PUT /api/v1/strategies/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(w, 400, "invalid_strategy_id", "策略标识无效")
			return
		}
		changeStrategy(w, r, store, id)
	})
	mux.HandleFunc("GET /api/v1/strategy-signals", func(w http.ResponseWriter, r *http.Request) {
		params := r.URL.Query()
		limitText := params.Get("limit")
		if limitText == "" {
			limitText = "100"
		}
		limit, cursor, err := pageParams(limitText, params.Get("cursor"))
		if err != nil || limit > 100 {
			apiError(w, 400, "invalid_signal_page", "信号分页上限为 100 条，游标必须为正整数")
			return
		}
		filter := storage.StrategySignalFilter{Before: cursor, Mode: params.Get("mode")}
		ruleText, versionText := params.Get("rule_id"), params.Get("version")
		if ruleText != "" || versionText != "" || filter.Mode != "" {
			ruleID, ruleErr := strconv.ParseInt(ruleText, 10, 64)
			version, versionErr := strconv.ParseInt(versionText, 10, 64)
			if ruleErr != nil || versionErr != nil || ruleID <= 0 || version <= 0 || (filter.Mode != "observation" && filter.Mode != "strict") {
				apiError(w, 400, "invalid_signal_filter", "请同时提供有效的策略、版本和模式")
				return
			}
			filter.RuleID, filter.Version = ruleID, version
		}
		rows, err := store.StrategySignalPage(r.Context(), time.Now().UnixMilli(), filter, limit+1)
		if err != nil {
			strategyError(w, err)
			return
		}
		next := ""
		if len(rows) > limit {
			rows = rows[:limit]
			next = rows[limit-1].ID
		}
		writeJSON(w, 200, map[string]any{"data": rows, "next_cursor": next})
	})
	mux.HandleFunc("GET /api/v1/strategy-signals/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(w, 400, "invalid_signal_id", "信号标识无效")
			return
		}
		now := time.Now().UnixMilli()
		var row storage.StrategySignal
		if raw := r.URL.Query().Get("as_of"); raw != "" {
			asOf, parseErr := strconv.ParseInt(raw, 10, 64)
			if parseErr != nil || asOf <= 0 || asOf > now {
				apiError(w, 400, "invalid_as_of", "as_of 必须为当前时刻以前的 UTC 毫秒")
				return
			}
			row, err = store.StrategySignalAsOf(r.Context(), id, asOf)
		} else {
			row, err = store.StrategySignal(r.Context(), id, now)
		}
		if err != nil {
			strategyError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"data": row})
	})
	mux.HandleFunc("PUT /api/v1/strategy-alerts/{id}/ack", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(w, 400, "invalid_alert_id", "提醒标识无效")
			return
		}
		if err := store.AcknowledgeStrategyAlert(r.Context(), id, time.Now().UnixMilli()); err != nil {
			strategyError(w, err)
			return
		}
		writeJSON(w, 200, map[string]bool{"acknowledged": true})
	})
	mux.HandleFunc("POST /api/v1/strategies/preview", func(writer http.ResponseWriter, request *http.Request) {
		var payload struct {
			Tree strategy.Tree `json:"tree"`
			IDs  []string      `json:"instrument_ids"`
			AsOf int64         `json:"as_of"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(writer, request.Body, 65536))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&payload); err != nil || decoder.Decode(new(any)) != io.EOF || len(payload.IDs) > 20 {
			apiError(writer, 400, "invalid_strategy_payload", "预览可指定最多 20 个交易对")
			return
		}
		if err := strategy.Validate(payload.Tree); err != nil {
			apiError(writer, 422, "invalid_strategy", err.Error())
			return
		}
		writeStrategyPreview(writer, request, store, payload.Tree, payload.IDs, payload.AsOf, nil)
	})
}

func writeStrategyPreview(w http.ResponseWriter, r *http.Request, store *storage.Store, tree strategy.Tree, ids []string, asOf int64, version *storage.StrategyVersion) {
	now := time.Now().UnixMilli()
	if asOf == 0 {
		asOf = now
	}
	if asOf < 0 || asOf > now {
		apiError(w, 400, "invalid_as_of", "as_of 必须是当前时刻以前的 UTC 毫秒")
		return
	}
	if len(ids) == 0 && tree.Scope == "static" {
		ids = tree.InstrumentIDs
	}
	if len(ids) > 20 {
		apiError(w, 400, "invalid_strategy_payload", "单个预览批次最多使用 20 个交易对")
		return
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		value, err := strconv.ParseInt(id, 10, 64)
		if err != nil || value <= 0 || strconv.FormatInt(value, 10) != id || seen[id] {
			apiError(w, 400, "invalid_preview_instrument", "预览交易对 ID 须为不重复的正整数文本")
			return
		}
		seen[id] = true
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	rows, err := previewStrategy(ctx, store, tree, ids, asOf)
	if err != nil {
		apiError(w, 500, "strategy_preview_failed", "读取预览证据失败")
		return
	}
	response := map[string]any{"data": rows, "as_of": asOf, "preview_limit": 20}
	if version != nil {
		response["version"], response["sha256"] = version.Version, version.Digest
	}
	writeJSON(w, 200, response)
}

func strategyError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, storage.ErrNotFound):
		apiError(w, 404, "strategy_not_found", "策略或提醒不存在")
	case errors.Is(err, storage.ErrConflict):
		apiError(w, 409, "revision_conflict", "策略已被更新，请先刷新")
	default:
		apiError(w, 500, "strategy_operation_failed", "策略操作失败")
	}
}

func changeStrategy(w http.ResponseWriter, r *http.Request, store *storage.Store, id int64) {
	var input struct {
		Name     string         `json:"name"`
		Tree     *strategy.Tree `json:"tree"`
		State    string         `json:"state"`
		Revision int            `json:"revision"`
		Restore  int            `json:"restore_version"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
		apiError(w, 400, "invalid_strategy_payload", "请求内容无效")
		return
	}
	if input.Name != "" && !storage.ValidRuleName(input.Name) || input.Restore < 0 || id == 0 && (input.Revision != 0 || input.Tree == nil || input.Restore != 0 || input.State != "" || !storage.ValidRuleName(input.Name)) || id != 0 && input.Revision <= 0 ||
		input.State != "" && !slices.Contains([]string{"draft", "observation", "enabled", "paused"}, input.State) || input.Tree != nil && input.Restore != 0 || (input.Tree != nil || input.Restore != 0) && input.State != "" {
		apiError(w, 422, "invalid_strategy_change", "请提交有效名称、版本及单一变更类型")
		return
	}
	if input.Tree != nil {
		if err := strategy.Validate(*input.Tree); err != nil {
			apiError(w, 422, "invalid_strategy", err.Error())
			return
		}
	}
	result, err := store.ChangeStrategy(r.Context(), id, storage.RuleChange{Name: input.Name, Tree: input.Tree, State: input.State, Revision: input.Revision, Restore: input.Restore}, time.Now().UnixMilli())
	if err != nil {
		strategyError(w, err)
		return
	}
	status := 200
	if id == 0 {
		status = 201
	}
	writeJSON(w, status, result)
}

type previewRow struct {
	InstrumentID string             `json:"instrument_id"`
	Symbol       string             `json:"symbol"`
	Evidence     strategy.Evidence  `json:"evidence"`
	Final        *strategy.Evidence `json:"final,omitempty"`
	Escalation   *strategy.Evidence `json:"escalation,omitempty"`
}

func previewStrategy(ctx context.Context, store *storage.Store, tree strategy.Tree, ids []string, asOf int64) ([]previewRow, error) {
	return scanStrategy(ctx, store, tree, ids, asOf, asOf, 20)
}

func scanStrategy(ctx context.Context, store *storage.Store, tree strategy.Tree, ids []string, cutoff, asOf int64, limit int) ([]previewRow, error) {
	marketKind := market.Kind("")
	if tree.Scope == "spot" || tree.Scope == "matched_usdt_spot_perpetual" {
		marketKind = market.Spot
	}
	if tree.Scope == "perpetual" {
		marketKind = market.Perpetual
	}
	result := make([]previewRow, 0)
	var cachedNews storage.DirectionalNewsWindow
	var newsErr error
	newsLoaded := false
	policyWatch := tree.Scope == "watch" && onlyPolicyLeaves(tree.Root) && (tree.Final == nil || onlyPolicyLeaves(*tree.Final)) && (tree.Escalation == nil || onlyPolicyLeaves(*tree.Escalation))
	for after := int64(0); ; {
		rows, err := store.Instruments(ctx, marketKind, after, 500)
		if err != nil {
			return nil, err
		}
		for _, item := range rows {
			id, err := strconv.ParseInt(item.ID, 10, 64)
			if err != nil {
				return nil, err
			}
			after = id
			if item.Status != "TRADING" || len(ids) > 0 && !slices.Contains(ids, item.ID) || tree.Scope == "watch" && !item.Watched || tree.Scope == "static" && !slices.Contains(tree.InstrumentIDs, item.ID) {
				continue
			}
			pair, err := store.ContractPair(ctx, id)
			if err != nil {
				return nil, err
			}
			if tree.Scope == "matched_usdt_spot_perpetual" && (pair.Spot == 0 || pair.Perpetual == 0) {
				continue
			}
			if policyWatch && len(ids) == 0 && (pair.Spot != 0 && id != pair.Spot || pair.Spot == 0 && id != pair.Perpetual) {
				continue
			}
			read := func(node strategy.Node) strategy.Observation {
				if node.Indicator == "confirmed_negative_news" {
					watermark := min(cutoff, asOf)
					if !newsLoaded {
						cachedNews, newsErr = store.DirectionalNews(ctx, watermark)
						newsLoaded = true
					}
					return negativeNewsObservation(cachedNews, newsErr, item.Ticker, watermark)
				}
				return strategyObservation(ctx, store, pair, node, cutoff, asOf)
			}
			evidence := strategy.Evaluate(tree.Root, asOf, read)
			row := previewRow{InstrumentID: item.ID, Symbol: item.Symbol, Evidence: evidence}
			if tree.Final != nil {
				final := strategy.Evaluate(*tree.Final, asOf, read)
				row.Final = &final
			}
			if tree.Escalation != nil {
				stronger := strategy.Evaluate(*tree.Escalation, asOf, read)
				row.Escalation = &stronger
			}
			result = append(result, row)
			if limit > 0 && len(result) == limit {
				return result, nil
			}
		}
		if len(rows) < 500 {
			return result, nil
		}
	}
}

func onlyPolicyLeaves(node strategy.Node) bool {
	if node.Op == "" {
		return node.Indicator == "I37.official_policy"
	}
	return len(node.Children) > 0 && !slices.ContainsFunc(node.Children, func(child strategy.Node) bool { return !onlyPolicyLeaves(child) })
}

func strategyObservation(ctx context.Context, store *storage.Store, pair storage.ContractPair, node strategy.Node, cutoff, asOf int64) strategy.Observation {
	unknown := func(reason string) strategy.Observation { return strategy.Observation{Reason: reason} }
	if node.Indicator == "confirmed_negative_news" || node.Indicator == "related_news" || node.Indicator == "I37.official_policy" {
		return strategyNewsObservation(ctx, store, pair.AssetID, node.Indicator, cutoff, asOf)
	}
	id := pair.Spot
	if node.Market == "perpetual" {
		id = pair.Perpetual
	}
	if id == 0 {
		return unknown("没有满足条件的交易市场")
	}
	if value, ok := templateMarketObservation(ctx, store, id, node, cutoff, asOf); ok {
		return value
	}
	if node.Indicator == "I26" {
		samples, err := store.Derivatives(ctx, id, asOf, 120)
		for len(samples) > 0 && samples[0].ObservedAt > cutoff {
			samples = samples[1:]
		}
		if err != nil || len(samples) == 0 || asOf-samples[0].ObservedAt > 180000 {
			return unknown("没有新鲜的永续持仓样本")
		}
		window := market.Interval(node.Window).Milliseconds()
		current, ok := new(big.Rat).SetString(samples[0].OpenInterest)
		if !ok {
			return unknown("持仓数值无效")
		}
		for _, row := range samples[1:] {
			age := samples[0].ObservedAt - row.ObservedAt
			if age < window-60000 {
				continue
			}
			if age > window+60000 {
				break
			}
			base, ok := new(big.Rat).SetString(row.OpenInterest)
			if ok && base.Sign() > 0 {
				value := ratio(current, base)
				return strategy.Observation{Value: formatRat(value), Exact: value.RatString(), ObservedAt: samples[0].ObservedAt, AvailableAt: max(samples[0].AvailableAt, row.AvailableAt)}
			}
		}
		return unknown("持仓窗口未覆盖")
	}
	if slices.Contains([]string{"I17.large_net", "I17.large_share", "I30.balance", "taker_sell_share"}, node.Indicator) {
		minutes := map[string]int64{"5m": 5, "1h": 60, "4h": 240, "24h": 1440}[node.Window]
		to := cutoff - cutoff%60000
		from := to - minutes*60000
		rows, err := store.TradeMinutes(ctx, id, from, to, asOf)
		if err != nil {
			return unknown("成交分钟读取失败")
		}
		volume := market.SummarizeTrades(rows, from, to)
		if volume.Status != "OK" {
			return unknown("完整逐分钟成交缺失")
		}
		available := to
		for _, row := range rows {
			available = max(available, row.AvailableAt)
		}
		if node.Indicator == "I17.large_net" {
			if volume.LargeNet == "" {
				return unknown("大额分档阈值缺失")
			}
			return strategy.Observation{Value: volume.LargeNet, ObservedAt: to, AvailableAt: available}
		}
		buy, _ := new(big.Rat).SetString(volume.Buy)
		sell, _ := new(big.Rat).SetString(volume.Sell)
		total := new(big.Rat).Add(buy, sell)
		if total.Sign() <= 0 {
			return unknown("无成交量分母")
		}
		var exact *big.Rat
		switch node.Indicator {
		case "I30.balance":
			exact = new(big.Rat).Quo(new(big.Rat).Sub(buy, sell), total)
		case "taker_sell_share":
			exact = new(big.Rat).Quo(sell, total)
		case "I17.large_share":
			if volume.LargeShare == nil || math.IsNaN(*volume.LargeShare) {
				return unknown("大额分档阈值缺失")
			}
			for _, row := range rows {
				left, _ := new(big.Rat).SetString(row.LargeBuy)
				right, _ := new(big.Rat).SetString(row.LargeSell)
				if exact == nil {
					exact = new(big.Rat)
				}
				exact.Add(exact, left)
				exact.Add(exact, right)
			}
			exact.Quo(exact, total)
		}
		return strategy.Observation{Value: formatRat(exact), Exact: exact.RatString(), ObservedAt: to, AvailableAt: available}
	}
	step := market.Interval(node.Window).Milliseconds()
	count := int64(1)
	switch node.Window {
	case "7d":
		step = 86400000
		count = 7
	case "30d":
		step = 86400000
		count = 30
	case "24h":
		step = 86400000
	}
	if node.Indicator == "quote_volume.rolling" || node.Indicator == "I02.range_rolling" {
		step = market.RadarHour
		count = 24
		if node.Indicator == "I02.range_rolling" {
			count *= 7
		}
	}
	if node.Indicator == "I09.volume_ratio" {
		count = 21
	}
	if node.Indicator == "I01.return" {
		count++
	}
	if step <= 0 {
		return unknown("不支持该窗口")
	}
	to := cutoff - cutoff%step
	from := to - count*step
	bars, err := store.BarsAsOf(ctx, id, step, from, to, asOf)
	if err != nil || int64(len(bars)) != count {
		return unknown("所需闭合 K 线不完整")
	}
	last := bars[len(bars)-1]
	available := to
	for index, bar := range bars {
		if !bar.Closed || bar.OpenAt != from+int64(index)*step {
			return unknown("K 线窗口存在缺口")
		}
		available = max(available, bar.AvailableAt)
	}
	var result string
	var exact *big.Rat
	switch node.Indicator {
	case "I01.return":
		current, ok := new(big.Rat).SetString(last.Close)
		base, valid := new(big.Rat).SetString(bars[0].Close)
		if ok && valid && base.Sign() > 0 {
			exact = ratio(current, base)
		}
	case "I02.range", "I02.range_rolling", "I02.position":
		low, high := new(big.Rat), new(big.Rat)
		for index, bar := range bars {
			left, ok := new(big.Rat).SetString(bar.Low)
			right, valid := new(big.Rat).SetString(bar.High)
			if !ok || !valid {
				return unknown("K 线价格无效")
			}
			if index == 0 || left.Cmp(low) < 0 {
				low.Set(left)
			}
			if right.Cmp(high) > 0 {
				high.Set(right)
			}
		}
		if node.Indicator != "I02.position" && low.Sign() > 0 {
			exact = ratio(high, low)
		}
		if node.Indicator == "I02.position" && high.Cmp(low) > 0 {
			close, ok := new(big.Rat).SetString(last.Close)
			if ok {
				exact = new(big.Rat).Quo(new(big.Rat).Sub(close, low), new(big.Rat).Sub(high, low))
			}
		}
	case "quote_volume":
		result = last.QuoteVolume
	case "quote_volume.rolling":
		exact = new(big.Rat)
		for _, row := range bars {
			value, ok := new(big.Rat).SetString(row.QuoteVolume)
			if !ok || value.Sign() < 0 {
				return unknown("滚动 24 小时成交额无效")
			}
			exact.Add(exact, value)
		}
	case "I09.volume_ratio":
		baseline := new(big.Rat)
		for _, row := range bars[:len(bars)-1] {
			value, ok := new(big.Rat).SetString(row.QuoteVolume)
			if !ok {
				return unknown("成交额无效")
			}
			baseline.Add(baseline, value)
		}
		value, ok := new(big.Rat).SetString(last.QuoteVolume)
		if ok && baseline.Sign() > 0 {
			exact = new(big.Rat).Quo(new(big.Rat).Mul(value, big.NewRat(20, 1)), baseline)
		}
	}
	if exact != nil {
		return strategy.Observation{Value: formatRat(exact), Exact: exact.RatString(), ObservedAt: to, AvailableAt: available}
	}
	if result == "" {
		return unknown("指标所需数值或分母不可用")
	}
	return strategy.Observation{Value: result, ObservedAt: to, AvailableAt: available}
}

func ratio(current, base *big.Rat) *big.Rat {
	return new(big.Rat).Sub(new(big.Rat).Quo(current, base), big.NewRat(1, 1))
}
func formatRat(value *big.Rat) string {
	return strings.TrimRight(strings.TrimRight(value.FloatString(18), "0"), ".")
}
