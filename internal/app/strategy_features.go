package app

import (
	"context"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"talon/internal/market"
	"talon/internal/news"
	"talon/internal/storage"
	"talon/internal/strategy"
	"time"
)

func strategyNewsObservation(ctx context.Context, store *storage.Store, asset int64, indicator string, cutoff, asOf int64) strategy.Observation {
	symbol, err := store.AssetTicker(ctx, asset)
	if err != nil {
		return strategy.Observation{Reason: "无法确认新闻目标资产"}
	}
	if indicator == "confirmed_negative_news" {
		watermark := min(cutoff, asOf)
		window, err := store.DirectionalNews(ctx, watermark)
		return negativeNewsObservation(window, err, symbol, watermark)
	}
	if indicator == "related_news" {
		watermark := min(cutoff, asOf)
		windows, err := store.NewsWindowsForAsset(ctx, symbol, watermark)
		if err != nil || len(windows) < 2 || windows[1].Truncated {
			return strategy.Observation{Reason: "相关新闻覆盖不足，不能认定无公开消息"}
		}
		window := windows[1]
		if window.Matches == 0 && window.State == "publication_unknown" {
			return strategy.Observation{Reason: "有相关报道缺少可核实的发布时间，不能认定无公开消息"}
		}
		if window.Matches == 0 && window.State != "no_match_in_tracked_sources" {
			return strategy.Observation{Reason: "相关新闻覆盖不足，不能认定无公开消息"}
		}
		return strategy.Observation{Value: strconv.Itoa(window.Matches), ObservedAt: watermark, AvailableAt: watermark}
	}
	watermark := min(cutoff, asOf)
	alerts, err := store.OfficialPolicyAlerts(ctx, watermark-60000, watermark)
	if err != nil {
		return strategy.Observation{Reason: "政策事件不可读"}
	}
	var severity int
	var evidence []string
	for _, alert := range alerts {
		if !news.MatchesAsset(alert.Title, symbol, symbol+"USDT") && news.Assess(alert.Source, alert.Category, alert.Title, alert.EmittedAt, watermark).Scope != "market" {
			continue
		}
		if alert.Importance > severity {
			severity, evidence = alert.Importance, []string{alert.EventID}
		} else if alert.Importance == severity && len(evidence) < 12 {
			evidence = append(evidence, alert.EventID)
		}
	}
	if severity == 0 {
		covered, err := store.TrackedPolicyCoverage(ctx, watermark-60000, watermark)
		if err != nil || !covered {
			return strategy.Observation{Reason: "该窗口政策来源覆盖不足，无法确认有无已采集事件"}
		}
	}
	return strategy.Observation{Value: strconv.Itoa(severity), ObservedAt: watermark, AvailableAt: watermark, NewsEventIDs: evidence}
}

func negativeNewsObservation(window storage.DirectionalNewsWindow, err error, symbol string, watermark int64) strategy.Observation {
	if err != nil {
		return strategy.Observation{Reason: "新闻方向证据读取失败"}
	}
	impact := window.ForAsset(symbol)
	switch impact.State {
	case "ready":
		return strategy.Observation{Value: strconv.Itoa(len(impact.MajorNegativeIDs)), ObservedAt: watermark, AvailableAt: watermark, NewsEventIDs: impact.MajorNegativeIDs}
	case "unreviewed":
		return strategy.Observation{Reason: "相关报道的当前版本仍有方向或发布时间待核验"}
	default:
		return strategy.Observation{Reason: "24 小时跟踪源覆盖不足，或达到扫描上限"}
	}
}

func templateMarketObservation(ctx context.Context, store *storage.Store, id int64, node strategy.Node, cutoff, asOf int64) (strategy.Observation, bool) {
	unknown := func(reason string) (strategy.Observation, bool) { return strategy.Observation{Reason: reason}, true }
	if node.Indicator == "I17.large_positive_buckets" {
		const minute, window = int64(60000), int64(300000)
		to := cutoff - cutoff%window
		from := to - 3*window
		rows, err := store.TradeMinutes(ctx, id, from, to, asOf)
		if err != nil || len(rows) != 15 {
			return unknown("最近三个 5 分钟桶的逐分钟成交不完整")
		}
		available, count := to, 0
		values := make([]string, 0, 3)
		var net big.Rat
		for index, row := range rows {
			if row.OpenAt != from+int64(index)*minute || row.Status != "OK" || len(row.Thresholds) < 2 {
				return unknown("近三桶成交缺口或大额阈值未预热")
			}
			buy, buyOK := new(big.Rat).SetString(row.LargeBuy)
			sell, sellOK := new(big.Rat).SetString(row.LargeSell)
			if !buyOK || !sellOK || buy.Sign() < 0 || sell.Sign() < 0 {
				return unknown("大额主动成交金额不可用")
			}
			net.Add(&net, buy).Sub(&net, sell)
			available = max(available, row.AvailableAt)
			if (index+1)%5 == 0 {
				values = append(values, formatRat(&net))
				if net.Sign() > 0 {
					count++
				}
				net.SetInt64(0)
			}
		}
		return strategy.Observation{Value: strconv.Itoa(count), ObservedAt: to, AvailableAt: available, Reference: "三个 5 分钟桶大额净额（由早至晚，USDT）：" + strings.Join(values, "、")}, true
	}
	if node.Indicator == "I10.oi_growth_rank" || node.Indicator == "I26" && node.Window == "15m" {
		to := cutoff - cutoff%market.OIStep
		from := to - market.OIStep
		if node.Indicator == "I10.oi_growth_rank" {
			from = to - int64(market.OIBaseline+1)*market.OIStep
		}
		rows, err := store.OIHistory(ctx, id, from, to, asOf)
		if err != nil {
			return unknown("读取持仓量历史失败")
		}
		growth := market.HistoricalOIGrowth(rows, to, asOf)
		if growth.Change == nil {
			return unknown("15 分钟持仓量端点缺失或当时不可见")
		}
		value, available := growth.Change, growth.AvailableAt
		if node.Indicator == "I10.oi_growth_rank" {
			if growth.Rank == nil {
				return unknown("30 天持仓变化基线覆盖不足（" + strconv.Itoa(growth.Samples) + " 个窗口）")
			}
			value, available = growth.Rank, growth.RankAvailableAt
		}
		return strategy.Observation{Value: formatRat(value), Exact: value.RatString(), ObservedAt: to, AvailableAt: available}, true
	}
	if node.Indicator == "I10.volume_rank" || node.Indicator == "I10.volume_q95_met" {
		step := market.Interval("4h").Milliseconds()
		to := cutoff - cutoff%step
		bars, err := store.BarsAsOf(ctx, id, step, to-181*step, to, asOf)
		if err != nil || len(bars) == 0 || bars[len(bars)-1].OpenAt != to-step {
			return unknown("未取得当前 4 小时成交额")
		}
		current := bars[len(bars)-1]
		if node.Indicator == "I10.volume_q95_met" {
			return volumeQ95Observation(bars[:len(bars)-1], current, to)
		}
		value := market.VolumeRank(bars, current, step, asOf)
		if value == nil {
			return unknown("30 天成交额基线覆盖不足")
		}
		return strategy.Observation{Value: strconv.FormatFloat(*value, 'f', 10, 64), ObservedAt: to, AvailableAt: asOf}, true
	}
	count := int64(25)
	switch node.Indicator {
	case "volume_streak":
		count = 3
	case "I02.prior_range", "cross_prior_high":
	default:
		return strategy.Observation{}, false
	}
	const hour = int64(time.Hour / time.Millisecond)
	to := cutoff - cutoff%hour
	from := to - count*hour
	bars, err := store.BarsAsOf(ctx, id, hour, from, to, asOf)
	if err != nil || int64(len(bars)) != count {
		return unknown("小时 K 线缺口")
	}
	for index, bar := range bars {
		if !bar.Closed || bar.OpenAt != from+int64(index)*hour {
			return unknown("小时 K 线缺口")
		}
	}
	var result *big.Rat
	if node.Indicator == "volume_streak" {
		streak := int64(1)
		for index := len(bars) - 1; index > 0; index-- {
			next, ok := new(big.Rat).SetString(bars[index].QuoteVolume)
			prior, valid := new(big.Rat).SetString(bars[index-1].QuoteVolume)
			if !ok || !valid {
				return unknown("无有效的成交额")
			}
			if next.Cmp(prior) <= 0 {
				break
			}
			streak++
		}
		result = big.NewRat(streak, 1)
	} else {
		high, low := new(big.Rat), new(big.Rat)
		for index, bar := range bars[:24] {
			upper, ok := new(big.Rat).SetString(bar.High)
			lower, valid := new(big.Rat).SetString(bar.Low)
			if !ok || !valid || lower.Sign() <= 0 {
				return unknown("价格范围无效")
			}
			if index == 0 || lower.Cmp(low) < 0 {
				low.Set(lower)
			}
			if upper.Cmp(high) > 0 {
				high.Set(upper)
			}
		}
		result = ratio(high, low)
		if node.Indicator == "cross_prior_high" {
			close, ok := new(big.Rat).SetString(bars[24].Close)
			if !ok {
				return unknown("收盘价无效")
			}
			result = big.NewRat(0, 1)
			if close.Cmp(high) > 0 {
				result.SetInt64(1)
			}
		}
	}
	return strategy.Observation{Value: formatRat(result), Exact: result.RatString(), ObservedAt: to, AvailableAt: asOf}, true
}

func volumeQ95Observation(prior []market.Bar, current market.Bar, to int64) (strategy.Observation, bool) {
	available := current.AvailableAt
	value, valid := new(big.Rat).SetString(current.QuoteVolume)
	if !current.Closed || !valid || value.Sign() < 0 {
		return strategy.Observation{Reason: "当前 4 小时成交额无效"}, true
	}
	values := make([]*big.Rat, 0, len(prior))
	for _, bar := range prior {
		volume, ok := new(big.Rat).SetString(bar.QuoteVolume)
		if bar.Closed && ok && volume.Sign() >= 0 {
			values = append(values, volume)
			available = max(available, bar.AvailableAt)
		}
	}
	if len(values) < 162 {
		return strategy.Observation{Reason: "4 小时成交额 Q95 基线不足（" + strconv.Itoa(len(values)) + " / 162）"}, true
	}
	slices.SortFunc(values, func(left, right *big.Rat) int { return left.Cmp(right) })
	threshold := values[(95*len(values)+99)/100-1]
	passed := "0"
	if value.Cmp(threshold) >= 0 {
		passed = "1"
	}
	return strategy.Observation{Value: passed, ObservedAt: to, AvailableAt: available, Reference: "当前成交额 " + formatRat(value) + " USDT；历史 Q95 " + formatRat(threshold) + " USDT（" + strconv.Itoa(len(values)) + " 桶）"}, true
}
