import type { Candle } from "@/components/crypto/candle-shape"
import type { Asset } from "./mockData"

export const periods = ["1H", "4H", "1D", "1W"] as const
export type Period = (typeof periods)[number]
const hours: Record<Period, number> = { "1H": 1, "4H": 4, "1D": 24, "1W": 168 }
const end = Date.UTC(2026, 11, 14) // Monday, aligned with the weekly close.
const hourMs = 3_600_000
const averageLength = 20

// Walk backwards from the demo quote. A fixed seed keeps overlapping timeframes consistent.
export function demoCandles(asset: Asset, period: Period, count: number) {
  let seed = Math.round(asset.last * 10000)
  function sample() {
    seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0
    return seed / 2 ** 32
  }

  const step = hours[period]
  const round = (price: number) => Number(price.toFixed(asset.decimals))
  const previousDay = round(asset.last / (1 + asset.change24h / 100))
  const bars: Candle[] = []
  let open: number = asset.last
  for (let offset = 0; offset < count + averageLength - 1; offset++) {
    const close = open
    let high = close
    let low = close
    for (let i = 1; i <= step; i++) {
      const age = offset * step + i
      const hourClose = open
      const move = (sample() - 0.5) * hourClose * 0.009
      // Constrain the last 24 hours to the percentage shown on the asset card.
      const drift = age <= 24 ? (previousDay - hourClose) / (25 - age) : 0
      open = age === 24 ? previousDay : round(hourClose + move + drift)
      high = Math.max(high, round(Math.max(open, hourClose) + sample() * hourClose * 0.002))
      low = Math.min(low, round(Math.min(open, hourClose) - sample() * hourClose * 0.002))
    }
    const start = new Date(end - (offset + 1) * step * hourMs)
    const label = start.toISOString().slice(0, 16).replace("T", " ")
    bars.push({ label, openClose: [open, close], high, low })
  }

  bars.reverse()
  return bars.slice(averageLength - 1).map((bar, index) => {
    const window = bars.slice(index, index + averageLength)
    const mean = window.reduce((sum, item) => sum + item.openClose[1], 0) / averageLength
    return { ...bar, mean }
  })
}
