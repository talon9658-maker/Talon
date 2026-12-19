import { message, request, write } from "./talon"

export const periods = ["5m", "15m", "1H", "4H", "1D", "1W"] as const
export type Period = typeof periods[number]
const minute = 60_000
const hour = minute * 60
const day = hour * 24
const steps = { "5m": minute * 5, "15m": minute * 15, "1H": hour, "4H": hour * 4, "1D": day, "1W": day * 7 }

interface Bar {
  open_at: number
  open: string
  high: string
  low: string
  close: string
  base_volume: string
  closed: boolean
}

export function aggregateBars(bars: Bar[], period: Period, from: number, to: number) {
  const step = steps[period]
  const byTime = new Map(bars.filter((bar) => bar.closed).map((bar) => [bar.open_at, bar]))
  const rows = []
  const closes: number[] = []
  let ema: number | null = null
  for (let time = from; time < to; time += step) {
    const label = new Date(time).toISOString().slice(0, 16).replace("T", " ")
    const count = period === "1W" ? 7 : 1
    const group: Bar[] = []
    for (let i = 0; i < count; i++) {
      const bar = byTime.get(time + i * day)
      if (bar) group.push(bar)
    }
    if (group.length !== count) {
      closes.length = 0
      ema = null
      rows.push({ label, time, openClose: null, mean: null, volume: null })
      continue
    }
    const close = Number(group[count - 1].close)
    closes.push(close)
    if (closes.length > 20) closes.shift()
    const mean = closes.length === 20 ? closes.reduce((sum, n) => sum + n, 0) / 20 : null
    ema = ema == null ? mean : ema + 2 / 21 * (close - ema)
    const spread = mean == null ? 0 : 2 * Math.sqrt(closes.reduce((sum, n) => sum + (n - mean) ** 2, 0) / 20)
    rows.push({
      label, time, mean, ema, upper: mean == null ? null : mean + spread, lower: mean == null ? null : mean - spread,
      openClose: [Number(group[0].open), close],
      high: Math.max(...group.map((bar) => Number(bar.high))),
      low: Math.min(...group.map((bar) => Number(bar.low))),
      volume: group.every((bar) => bar.base_volume) ? group.reduce((sum, bar) => sum + Number(bar.base_volume), 0) : null,
    })
  }
  const visible = rows.slice(-40)
  return visible.some((row) => row.openClose) ? visible : []
}

interface BarResponse {
  data: Bar[]
  gaps: unknown[]
  as_of: number
}

// Go accepts one history repair at a time. A card and the main chart can request the same window.
let queue = Promise.resolve()
const pending = new Map<string, { task: Promise<BarResponse>, readers: AbortSignal[] }>()

function fillHistory(query: string, signal: AbortSignal) {
  const existing = pending.get(query)
  if (existing) {
    existing.readers.push(signal)
    return existing.task
  }
  const readers = [signal]
  const task = queue.then(() => {
    if (readers.every((reader) => reader.aborted)) throw new DOMException("Aborted", "AbortError")
    return write<BarResponse>("bars/backfill?" + query, undefined)
  })
  pending.set(query, { task, readers })
  const finish = () => { pending.delete(query) }
  queue = task.then(finish, finish)
  return task
}

export async function loadBars(key: string, signal: AbortSignal) {
  const [id, interval] = key.split(":")
  const period = interval as Period
  const step = steps[period]
  // Unix epoch starts on Thursday. Binance weekly buckets start on Monday.
  const offset = period === "1W" ? 4 * day : 0
  const to = Math.floor((Date.now() - offset) / step) * step + offset
  const from = to - step * 59
  const query = new URLSearchParams({ instrument_id: id, interval: period === "1W" ? "1d" : period.toLowerCase(), from: String(from), to: String(to) }).toString()
  let result = await request<BarResponse>("bars?" + query, { signal })
  let warning = ""
  if (result.gaps?.length && !signal.aborted) {
    try {
      result = await fillHistory(query, signal)
    } catch (error) {
      warning = message(error)
    }
  }
  return { rows: aggregateBars(result.data ?? [], period, from, to), step, asOf: result.as_of, gaps: result.gaps?.length ?? 0, warning }
}
