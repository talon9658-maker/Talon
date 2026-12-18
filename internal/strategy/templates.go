package strategy

type Template struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Note string `json:"note,omitempty"`
	Tree Tree   `json:"tree"`
}

func leaf(indicator, market, window, unit, cmp, value string) Node {
	return Node{Indicator: indicator, Market: market, Window: window, Unit: unit, Compare: cmp, Value: value}
}
func and(nodes ...Node) Node { return Node{Op: "AND", Children: nodes} }
func or(nodes ...Node) Node  { return Node{Op: "OR", Children: nodes} }
func template(id, name, scope, clock string, confirm int, root Node) Template {
	return Template{ID: id, Name: name, Tree: Tree{Schema: 1, Scope: scope, Clock: clock, Mode: "observation", ConfirmWindows: confirm, Root: root}}
}

func Templates() []Template {
	spot := func(indicator, window, op, value string) Node {
		return leaf(indicator, "spot", window, "ratio", op, value)
	}
	perp := func(indicator, window, op, value string) Node {
		return leaf(indicator, "perpetual", window, "ratio", op, value)
	}
	rows := []Template{
		template("S001", "潜在筹码聚集", "spot", "close:1h", 1, and(spot("I02.range", "7d", "lt", "0.15"), spot("I02.position", "30d", "lte", "0.35"), leaf("I17.large_net", "spot", "24h", "USDT", "gt", "0"), spot("I10.volume_rank", "4h", "gte", "0.95"))),
		template("S002", "低位温和放量", "spot", "close:1h", 1, and(spot("I02.position", "30d", "lte", "0.30"), leaf("volume_streak", "spot", "1h", "count", "gte", "3"), spot("I09.volume_ratio", "1h", "gte", "1.5"), spot("I09.volume_ratio", "1h", "lt", "3"))),
		template("S003", "持续大额买入", "spot", "close:5m", 3, leaf("I17.large_net", "spot", "5m", "USDT", "gt", "0")),
		template("S009", "横盘突破", "spot", "close:1h", 1, and(spot("I02.prior_range", "24h", "lt", "0.10"), leaf("cross_prior_high", "spot", "1h", "count", "eq", "1"), spot("I09.volume_ratio", "1h", "gte", "2"))),
		template("S015", "异常增仓", "perpetual", "close:15m", 1, and(perp("I26", "15m", "gt", "0.05"), perp("I10.oi_growth_rank", "15m", "gte", "0.95"))),
		template("S016", "横盘增仓", "matched_usdt_spot_perpetual", "close:1h", 1, and(spot("I02.range", "1h", "lt", "0.02"), perp("I26", "1h", "gte", "0.10"))),
		template("S020", "现货与永续成交背离", "matched_usdt_spot_perpetual", "close:5m", 2, or(and(spot("I30.balance", "5m", "gte", "0.20"), perp("I30.balance", "5m", "lte", "-0.20")), and(spot("I30.balance", "5m", "lte", "-0.20"), perp("I30.balance", "5m", "gte", "0.20")))),
		template("S022", "重大政策", "watch", "close:1m", 1, leaf("I37.official_policy", "asset", "1m", "score", "gte", "70")),
		template("S026", "无已知公开消息的异动", "spot", "close:5m", 1, and(or(spot("I01.return", "5m", "gte", "0.05"), spot("I01.return", "5m", "lte", "-0.05")), spot("I09.volume_ratio", "5m", "gte", "3"), leaf("related_news", "asset", "2h", "count", "eq", "0"))),
		template("S031", "集中抛售风险", "spot", "close:5m", 1, and(spot("I01.return", "5m", "lte", "-0.03"), leaf("I17.large_net", "spot", "5m", "USDT", "lt", "0"), spot("taker_sell_share", "5m", "gte", "0.70"), spot("I09.volume_ratio", "5m", "gte", "2"))),
		template("T05-06", "量价、增仓与新闻门禁（示例）", "matched_usdt_spot_perpetual", "close:1h", 1, and(
			leaf("quote_volume.rolling", "spot", "24h", "USDT", "gt", "10000000"),
			spot("I02.range_rolling", "7d", "lt", "0.15"),
			leaf("I10.volume_q95_met", "spot", "4h", "count", "eq", "1"),
			perp("I26", "1h", "gt", "0.10"),
			leaf("I17.large_positive_buckets", "spot", "15m", "count", "eq", "3"),
			leaf("confirmed_negative_news", "asset", "24h", "count", "eq", "0"),
		)),
	}
	rows[2].Tree.Final = &Node{Indicator: "I17.large_share", Market: "spot", Window: "5m", Unit: "ratio", Compare: "gte", Value: "0.30"}
	rows[4].Note = "持仓历史分位缺少 30 天覆盖时保持未知。"
	rows[7].Note = "官方重大政策到达时自动生成站内情报提醒。本模板可另存为自选资产的分钟级观察规则。"
	rows[8].Note = "来源覆盖未连续确认时保持未知。"
	strongMove := or(spot("I01.return", "5m", "gte", "0.10"), spot("I01.return", "5m", "lte", "-0.10"))
	rows[8].Tree.Escalation = &strongMove
	strongSelloff := spot("I01.return", "5m", "lte", "-0.06")
	rows[9].Tree.Escalation = &strongSelloff
	rows[10].Note = "验收示例。使用滚动 24h 和 7d 小时线；最近三个完整 5m 桶须分别为正。任一必要证据缺失不确认。"
	for index := range rows {
		switch rows[index].ID {
		case "S001", "S002", "S003", "S009", "T05-06":
			rows[index].Tree.SampleGroup = "opportunity"
		case "S031":
			rows[index].Tree.SampleGroup = "risk"
		case "S022", "S026":
			rows[index].Tree.SampleGroup = "news"
		}
	}
	return rows
}
