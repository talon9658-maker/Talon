import type { BarShapeProps } from "recharts"

export interface Candle {
  label: string
  forming?: boolean
  openClose: [number, number]
  high: number
  low: number
}

// Map the entire wick to the bar so the axis includes highs and lows even for a doji.
export function candleRange(candle: Candle) {
  return candle.openClose ? [candle.low, candle.high] : null
}

export function CandleShape({ payload, x, y, width, height }: BarShapeProps) {
  const candle = payload as Candle | undefined
  if (!candle?.openClose || x == null || y == null) return null

  const { low, high, openClose: [open, close] } = candle
  const scale = high === low ? 0 : height / (high - low)
  const top = y + (high - Math.max(open, close)) * scale
  const bodyHeight = Math.max(1, Math.abs(close - open) * scale)
  const center = x + width / 2

  return (
    <g className={close >= open ? "text-emerald-500" : "text-rose-500"}>
      <line x1={center} x2={center} y1={y} y2={y + height} stroke="currentColor" />
      <rect x={x} y={top} width={width} height={bodyHeight} fill="currentColor"
        fillOpacity={candle.forming ? 0.3 : 1} stroke={candle.forming ? "currentColor" : "none"} strokeDasharray="3 2" />
    </g>
  )
}
