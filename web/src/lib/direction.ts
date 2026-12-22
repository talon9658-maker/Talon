import type { IndicatorBar } from "./indicators"

export interface DirectionEvidence {
  label: string
  reading: string
  direction: -1 | 0 | 1
}

export interface DirectionAssessment {
  direction: "偏多" | "偏空" | "中性" | "样本不足"
  confidence: number | null
  coverage: number
  evidence: DirectionEvidence[]
  opposing: DirectionEvidence[]
  invalidation: string
}

export function assessDirection(rows: IndicatorBar[]): DirectionAssessment {
  const latest = [...rows].reverse().find(row => row.openClose != null)
  if (!latest?.openClose) return { direction: "样本不足", confidence: null, coverage: 0, evidence: [], opposing: [], invalidation: "等待完整 K 线" }
  const close = latest.openClose[1]
  const signals: DirectionEvidence[] = []
  if (latest.ema20 != null && latest.ema50 != null) {
    signals.push({ label: "EMA20 / EMA50", reading: latest.ema20 > latest.ema50 ? "短均线高于长均线" : "短均线低于长均线", direction: latest.ema20 > latest.ema50 ? 1 : latest.ema20 < latest.ema50 ? -1 : 0 })
  }
  if (latest.ema20 != null) {
    signals.push({ label: "收盘价 / EMA20", reading: latest.ema20 < close ? "收盘价在均线上方" : "收盘价在均线下方", direction: close > latest.ema20 ? 1 : close < latest.ema20 ? -1 : 0 })
  }
  if (latest.rsi14 != null) {
    const direction = latest.rsi14 >= 55 ? 1 : latest.rsi14 <= 45 ? -1 : 0
    signals.push({ label: "RSI14", reading: latest.rsi14.toFixed(1) + (direction > 0 ? " · 动量偏强" : direction < 0 ? " · 动量偏弱" : " · 中性区间"), direction })
  }
  if (latest.macdHist != null) {
    const direction = latest.macdHist > 0 ? 1 : latest.macdHist < 0 ? -1 : 0
    signals.push({ label: "MACD 柱", reading: latest.macdHist.toFixed(5) + (direction > 0 ? " · 正向" : direction < 0 ? " · 负向" : " · 持平"), direction })
  }
  const coverage = signals.length
  const score = signals.reduce((sum, signal) => sum + signal.direction, 0)
  const direction = coverage < 3 ? "样本不足" : score >= 2 ? "偏多" : score <= -2 ? "偏空" : "中性"
  const signedDirection = direction === "偏多" ? 1 : direction === "偏空" ? -1 : 0
  return {
    direction, confidence: coverage >= 3 ? Math.round(Math.abs(score) / coverage * 100) : null, coverage,
    evidence: signals.filter(signal => signal.direction === signedDirection && signedDirection !== 0),
    opposing: signals.filter(signal => signal.direction === -signedDirection && signedDirection !== 0),
    invalidation: latest.ema20 == null ? "EMA20 尚未预热" : signedDirection > 0 ? "参考失效条件为收盘跌回 EMA20 下方" : signedDirection < 0 ? "参考失效条件为收盘升回 EMA20 上方" : "方向条件尚未形成共识",
  }
}
