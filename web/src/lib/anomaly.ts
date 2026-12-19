const rules: Record<string, { name: string, basis: string }> = {
  volume_spike: { name: "成交额放大", basis: "本分钟成交额与此前 20 分钟的每分钟平均成交额相比" },
  scan_price_up: { name: "5 分钟快速上涨", basis: "最新报价与 5 分钟前的报价相比" },
  scan_price_down: { name: "5 分钟快速下跌", basis: "最新报价与 5 分钟前的报价相比" },
  price_up: { name: "1 分钟快速上涨", basis: "本分钟收盘价与上一分钟收盘价相比" },
  price_down: { name: "1 分钟快速下跌", basis: "本分钟收盘价与上一分钟收盘价相比" },
  funding_extreme: { name: "资金费率异常", basis: "按资金费率的绝对值判断" },
  oi_change: { name: "持仓量异动", basis: "与约 5 分钟前的持仓量相比，按变化幅度判断" },
}

export function anomalyName(kind: string) {
  return rules[kind]?.name ?? "其他异动"
}

export function anomalyBasis(kind: string) {
  const basis = rules[kind]?.basis
  return basis && basis + "，连续两次达到阈值触发"
}

export function anomalyReading({ kind, value, threshold }: { kind: string, value: number, threshold: number }) {
  if (kind === "volume_spike") return value.toFixed(2) + " 倍 / ≥ " + threshold + " 倍"
  if (!rules[kind]) return value + " / " + threshold
  const rate = (value * 100).toFixed(kind === "funding_extreme" ? 4 : 2) + "%"
  const limit = Number((threshold * 100).toFixed(4)) + "%"
  if (kind.endsWith("_down")) return rate + " / ≤ -" + limit
  if (kind.endsWith("_up")) return "+" + rate + " / ≥ +" + limit
  return rate + " / 绝对值 ≥ " + limit
}

const states: Record<string, string> = {
  triggered: "已触发", active: "持续中", recovered: "已恢复", open: "持续中",
  pending: "追踪中", awaiting_capture: "等待采样", sealed: "追踪完成", not_recorded: "无追踪记录",
  OK: "正常", WARMUP: "当时尚未完成采样", GAP: "当时数据有缺口", STALE: "当时数据已过期", UNAVAILABLE: "当时无可用数据",
}

export function anomalyState(state: string) {
  return states[state] ?? "状态未知"
}
