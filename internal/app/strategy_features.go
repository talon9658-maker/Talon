package app

import (
	"context"
	"math/big"
	"strconv"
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
	if indicator == "related_news" {
		windows, err := store.NewsWindowsForAsset(ctx, symbol, cutoff)
		if err != nil || len(windows) < 2 || len(windows[1].Articles) == 0 && windows[1].State != "no_match_in_tracked_sources" {
			return strategy.Observation{Reason: "相关新闻覆盖不足，不能认定无公开消息"}
		}
		return strategy.Observation{Value: strconv.Itoa(len(windows[1].Articles)), ObservedAt: cutoff, AvailableAt: asOf}
	}
	alerts, err := store.NewsAlerts(ctx)
	if err != nil {
		return strategy.Observation{Reason: "政策事件不可读"}
	}
	for _, alert := range alerts {
		if alert.EmittedAt <= cutoff-60000 || alert.EmittedAt > cutoff || alert.EmittedAt > asOf || alert.Category != "macro" && alert.Category != "regulation" {
			continue
		}
		if !news.MatchesAsset(alert.Title, symbol, symbol+"USDT") && news.Assess(alert.Source, alert.Category, alert.Title, alert.EmittedAt, asOf).Scope != "market" {
			continue
		}
		return strategy.Observation{Value: strconv.Itoa(alert.Importance), ObservedAt: cutoff, AvailableAt: max(cutoff, alert.EmittedAt)}
	}
	return strategy.Observation{Reason: "该窗口未取得已确认重大政策事件"}
}

func templateMarketObservation(ctx context.Context, store *storage.Store, id int64, node strategy.Node, cutoff, asOf int64) (strategy.Observation, bool) {
	unknown := func(reason string) (strategy.Observation, bool) { return strategy.Observation{Reason: reason}, true }
	if node.Indicator == "I10.oi_growth_rank" {
		return unknown("暂缺同口径的持仓量历史分位")
	}
	if node.Indicator == "I10.volume_rank" {
		step := market.Interval("4h").Milliseconds()
		to := cutoff - cutoff%step
		bars, err := store.BarsAsOf(ctx, id, step, to-181*step, to, asOf)
		if err != nil || len(bars) == 0 || bars[len(bars)-1].OpenAt != to-step {
			return unknown("未取得当前 4 小时成交额")
		}
		value := market.VolumeRank(bars, bars[len(bars)-1], step, asOf)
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
