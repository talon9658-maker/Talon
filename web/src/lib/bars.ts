import { message, request, stamp, write } from "./talon"

export const periods = ["5m", "15m", "1H", "4H", "1D", "1W"] as const
export type Period = typeof periods[number]
const minute = 60_000
const hour = minute * 60
const day = hour * 24
export const steps = { "5m": minute * 5, "15m": minute * 15, "1H": hour, "4H": hour * 4, "1D": day, "1W": day * 7 }

export interface Bar {
  open_at: number
  open: string
  high: string
  low: string
  close: string
  base_volume: string
  closed: boolean
  available_at: number
}

function periodStart(period: Period, time: number) {
  // Binance weekly buckets start on Monday at 00:00 UTC.
  const offset = period === "1W" ? 4 * day : 0
  return Math.floor((time - offset) / steps[period]) * steps[period] + offset
}

function candle(group: Bar[], time: number) {
  return {
    time, label: stamp(time).slice(0, 16),
    openClose: [Number(group[0].open), Number(group[group.length - 1].close)],
    high: Math.max(...group.map(bar => Number(bar.high))),
    low: Math.min(...group.map(bar => Number(bar.low))),
    volume: group.every(bar => bar.base_volume) ? group.reduce((sum, bar) => sum + Number(bar.base_volume), 0) : null,
  }
}

export function aggregateBars(bars: Bar[], period: Period, from: number, to: number) {
  const step = steps[period]
  const byTime = new Map(bars.filter((bar) => bar.closed).map((bar) => [bar.open_at, bar]))
  const rows = []
  const closes: number[] = []
  let ema: number | null = null
  for (let time = from; time < to; time += step) {
    const count = period === "1W" ? 7 : 1
    const group: Bar[] = []
    for (let i = 0; i < count; i++) {
      const bar = byTime.get(time + i * day)
      if (bar) group.push(bar)
    }
    if (group.length !== count) {
      closes.length = 0
      ema = null
      rows.push({ label: stamp(time).slice(0, 16), time, openClose: null, mean: null, volume: null })
      continue
    }
    const close = Number(group[count - 1].close)
    closes.push(close)
    if (closes.length > 20) closes.shift()
    const mean = closes.length === 20 ? closes.reduce((sum, n) => sum + n, 0) / 20 : null
    ema = ema == null ? mean : ema + 2 / 21 * (close - ema)
    const spread = mean == null ? 0 : 2 * Math.sqrt(closes.reduce((sum, n) => sum + (n - mean) ** 2, 0) / 20)
    rows.push({
      ...candle(group, time), mean, ema, upper: mean == null ? null : mean + spread, lower: mean == null ? null : mean - spread,
    })
  }
  return rows
}

export interface BarResponse {
  data: Bar[]
  gaps: unknown[]
  as_of: number
}

export function liveWindows(id: string, period: Period, now: number) {
  const from = periodStart(period, now)
  const split = Math.max(from, Math.floor(now / hour) * hour)
  const to = Math.floor(now / minute) * minute + minute
  const path = "bars?instrument_id=" + id
  return {
    from, split, to, end: from + steps[period],
    hours: split > from ? path + "&interval=1h&from=" + from + "&to=" + split : null,
    minutes: path + "&interval=1m&from=" + split + "&to=" + to,
  }
}

// A snapshot is usable only when every interval from the open is present.
export function formingCandle(window: ReturnType<typeof liveWindows>, now: number, hours?: BarResponse, minutes?: BarResponse) {
  const prefix = hours?.data ?? []
  const tail = minutes?.data ?? []
  if (prefix.length !== (window.split - window.from) / hour || tail.length !== (window.to - window.split) / minute) return null
  if (prefix.some((bar, i) => !bar.closed || bar.open_at !== window.from + i * hour)) return null
  if (tail.some((bar, i) => bar.open_at !== window.split + i * minute || bar.closed !== (i < tail.length - 1))) return null
  const observed = tail[tail.length - 1].available_at
  if (!minutes || !observed || Math.max(now, minutes.as_of) - observed > 20_000) return null
  return preview([...prefix, ...tail], window.from, observed)
}

function preview(bars: Bar[], time: number, observed: number) {
  return { ...candle(bars, time), observed, mean: null, ema: null, upper: null, lower: null }
}

export function streamCandle(bar: Bar | undefined, from: number, now: number) {
  if (!bar || bar.closed || bar.open_at !== from || now - bar.available_at > 20_000) return null
  return preview([bar], from, bar.available_at)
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

export async function loadBars(key: string, signal: AbortSignal, to: number, count: number) {
  const [id, interval] = key.split(":")
  const period = interval as Period
  const step = steps[period]
  const from = to - step * (count + 19)
  const source = period === "1W" ? "1d" : period.toLowerCase()
  const pageSize = 500 * (period === "1W" ? day : step)
  const bars: Bar[] = []
  let gaps = 0
  let asOf = 0
  let warning = ""
  for (let end = to; end > from; end -= pageSize) {
    const start = Math.max(from, end - pageSize)
    const query = new URLSearchParams({ instrument_id: id, interval: source, from: String(start), to: String(end) }).toString()
    let result = await request<BarResponse>("bars?" + query, { signal })
    if (result.gaps?.length && !signal.aborted && !warning) {
      try {
        result = await fillHistory(query, signal)
      } catch (error) {
        warning = message(error)
      }
    }
    bars.push(...(result.data ?? []))
    asOf = Math.max(asOf, result.as_of)
    gaps += result.gaps?.length ?? 0
  }
  const rows = aggregateBars(bars, period, from, to).slice(-count)
  return { rows, to, asOf, gaps, warning }
}
