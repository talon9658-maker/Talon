"use client"

import * as React from "react"
import { ArrowDownRightIcon, ArrowUpRightIcon, StarIcon } from "lucide-react"
import { motion } from "motion/react"
import { Bar, BarChart, CartesianGrid, Cell, ReferenceLine, ResponsiveContainer, Tooltip, XAxis, YAxis, type BarShapeProps } from "recharts"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { ChartContainer } from "@/components/ui/chart"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"

type Kind = "SPOT" | "USDT_PERP"
type Interval = "15m" | "1h" | "4h" | "1d"
export type CryptoPrices = Record<string, number>
type Instrument = { id: string; asset_id: string; symbol: string; watched: boolean; watch_revision: number }
type Quote = { instrument_id: string; last: string; change_24h: string; quote_volume: string; quality: "OK" | "STALE"; observed_at: number }
type BarRow = { open_at: number; open: string; high: string; low: string; close: string; quote_volume: string; closed: boolean }
type Candle = { label: string; openClose: [number, number]; high: number; low: number }

const intervalMs: Record<Interval, number> = { "15m": 900000, "1h": 3600000, "4h": 14400000, "1d": 86400000 }
const clock = new Intl.DateTimeFormat("zh-CN", { timeZone: "Asia/Shanghai", dateStyle: "short", timeStyle: "short" })
const number = new Intl.NumberFormat("zh-CN", { maximumSignificantDigits: 8 })

function CandleShape({ payload, x, y, width, height }: BarShapeProps) {
  const candle = payload as Candle | undefined
  if (!candle || x == null || y == null) return null
  const open = candle.openClose[0]
  const close = candle.openClose[1]
  const color = close >= open ? "#10b981" : "#f43f5e"
  const ratio = Math.abs(height / (open - close)) || 0
  const wick = "M " + (x + width / 2) + " " + y + " V " + (y - (candle.high - Math.max(open, close)) * ratio) + " M " + (x + width / 2) + " " + (y + height) + " V " + (y + height + (Math.min(open, close) - candle.low) * ratio)
  return <g><rect x={x} y={y} width={width} height={Math.max(height, 1)} fill={color} rx={1} /><path d={wick} stroke={color} strokeWidth={1} /></g>
}

function useMarketData(kind: Kind) {
  const [instruments, setInstruments] = React.useState<Instrument[]>([])
  const [quotes, setQuotes] = React.useState<Map<string, Quote>>(new Map())
  const [connected, setConnected] = React.useState(false)
  const [error, setError] = React.useState("")

  React.useEffect(() => {
    const controller = new AbortController()
    void fetch("/api/v1/instruments?kind=" + kind + "&limit=500", { cache: "no-store", signal: controller.signal })
      .then(async (response) => { if (!response.ok) throw new Error("暂时无法读取交易目录"); return response.json() as Promise<{ data: Instrument[] }> })
      .then((payload) => { if (!controller.signal.aborted) { setInstruments(payload.data.filter((item) => item.watched)); setError("") } })
      .catch((failure: Error) => { if (!controller.signal.aborted) setError(failure.message) })
    return () => controller.abort()
  }, [kind])

  React.useEffect(() => {
    let socket: WebSocket | undefined
    let retry: ReturnType<typeof setTimeout> | undefined
    let disposed = false
    const connect = async () => {
      try {
        const response = await fetch("/api/v1/session", { headers: { "X-Talon-Session": "1" }, credentials: "same-origin", cache: "no-store" })
        if (!response.ok) throw new Error("本机会话未就绪")
      } catch (failure) {
        if (!disposed) { setError(failure instanceof Error ? failure.message : "行情连接失败"); retry = setTimeout(connect, 3000) }
        return
      }
      if (disposed) return
      const url = new URL("/ws/v1", window.location.href)
      url.protocol = url.protocol === "https:" ? "wss:" : "ws:"
      socket = new WebSocket(url)
      let epoch = ""
      let sequence = 0
      socket.onopen = () => setConnected(true)
      socket.onmessage = (event) => {
        const frame = JSON.parse(event.data) as { op: string; epoch?: string; schema?: number; seq?: number; prev_seq?: number; data?: Quote[] }
        if (frame.op === "hello" && frame.schema === 1 && frame.epoch) { epoch = frame.epoch; socket?.send(JSON.stringify({ op: "subscribe", topic: "quotes", subscription: "market", kind })) }
        if ((frame.op === "snapshot" || frame.op === "delta") && frame.epoch === epoch && frame.seq === sequence + 1 && frame.prev_seq === sequence && Array.isArray(frame.data)) {
          sequence = frame.seq
          setQuotes((current) => { const next = frame.op === "snapshot" ? new Map<string, Quote>() : new Map(current); frame.data?.forEach((quote) => next.set(quote.instrument_id, quote)); return next })
        }
      }
      socket.onclose = () => { if (!disposed) { setConnected(false); retry = setTimeout(connect, 3000) } }
    }
    void connect()
    return () => { disposed = true; clearTimeout(retry); socket?.close() }
  }, [kind])

  return { instruments, quotes, connected, error }
}

export function CryptoPageClient() {
  const [kind, setKind] = React.useState<Kind>("SPOT")
  const [selectedId, setSelectedId] = React.useState("")
  const [interval, setInterval] = React.useState<Interval>("1h")
  const [bars, setBars] = React.useState<BarRow[]>([])
  const [historyAt, setHistoryAt] = React.useState<number>()
  const [historyError, setHistoryError] = React.useState("")
  const { instruments, quotes, connected, error } = useMarketData(kind)
  const selected = instruments.find((item) => item.id === selectedId) ?? instruments[0]
  const quote = selected ? quotes.get(selected.id) : undefined

  React.useEffect(() => {
    if (!selected) return
    const step = intervalMs[interval]
    const to = Math.floor(Date.now() / step) * step + step
    const from = Math.max(step, to - 120 * step)
    const controller = new AbortController()
    void fetch("/api/v1/bars?instrument_id=" + selected.id + "&interval=" + interval + "&from=" + from + "&to=" + to, { cache: "no-store", signal: controller.signal })
      .then(async (response) => { if (!response.ok) throw new Error("历史行情读取失败"); return response.json() as Promise<{ data: BarRow[]; as_of: number }> })
      .then((payload) => { if (!controller.signal.aborted) { setBars(payload.data); setHistoryAt(payload.as_of); setHistoryError("") } })
      .catch((failure: Error) => { if (!controller.signal.aborted) setHistoryError(failure.message) })
    return () => controller.abort()
  }, [selected, interval])

  const candles: Candle[] = bars.map((bar) => ({ label: clock.format(bar.open_at), openClose: [Number(bar.open), Number(bar.close)], high: Number(bar.high), low: Number(bar.low) }))
  const change = quote ? Number(quote.change_24h) * 100 : undefined
  const status = connected && quote?.quality === "OK" ? "实时行情" : quote?.quality === "STALE" ? "报价已过期" : "等待报价"

  return <div className="grid gap-4 px-4 pb-6 lg:grid-cols-12">
    <div className="space-y-4 lg:col-span-8">
      <div className="flex flex-wrap items-center justify-between gap-3"><div><p className="text-xs uppercase tracking-widest text-muted-foreground">Talon market intelligence</p><h1 className="text-xl font-semibold">关注资产行情</h1></div><Select value={kind} onValueChange={(value) => { setKind(value as Kind); setBars([]) }}><SelectTrigger className="w-32"><SelectValue /></SelectTrigger><SelectContent><SelectItem value="SPOT">现货</SelectItem><SelectItem value="USDT_PERP">USDT 永续</SelectItem></SelectContent></Select></div>
      {error && <p className="rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm text-destructive">{error}</p>}
      {!instruments.length && !error && <Card><CardContent className="flex min-h-48 flex-col items-center justify-center gap-2 text-center"><StarIcon className="size-6 text-muted-foreground" /><p className="font-medium">还没有关注资产</p><p className="max-w-sm text-sm text-muted-foreground">从 Talon 的雷达或异动记录中加入自选资产后，这里会显示对应走势。</p></CardContent></Card>}
      {!!instruments.length && <div className="grid gap-3 sm:grid-cols-3">{instruments.map((item) => { const itemQuote = quotes.get(item.id); const itemChange = itemQuote ? Number(itemQuote.change_24h) * 100 : undefined; const active = item.id === selected?.id; return <motion.button key={item.id} type="button" whileHover={{ y: -2 }} onClick={() => setSelectedId(item.id)} className={active ? "rounded-xl text-left ring-2 ring-primary" : "rounded-xl text-left"}><Card className="h-full"><CardContent className="space-y-3 pt-1"><div className="flex items-center justify-between"><div><p className="font-medium">{item.symbol}</p><p className="text-xs text-muted-foreground">{kind === "SPOT" ? "现货" : "USDT 永续"}</p></div><StarIcon className="size-4 fill-amber-400 text-amber-400" /></div><p className="text-xl font-bold tabular-nums">{itemQuote?.last ?? "—"}</p><p className={itemChange == null ? "text-sm text-muted-foreground" : itemChange >= 0 ? "flex items-center gap-1 text-sm font-medium text-emerald-500" : "flex items-center gap-1 text-sm font-medium text-rose-500"}>{itemChange == null ? status : <>{itemChange >= 0 ? <ArrowUpRightIcon className="size-4" /> : <ArrowDownRightIcon className="size-4" />}{itemChange > 0 ? "+" : ""}{itemChange.toFixed(2)}% <span className="text-xs text-muted-foreground">24h</span></>}</p></CardContent></Card></motion.button> })}</div>}
      {!!selected && <Card><CardHeader className="flex-row items-center justify-between space-y-0"><div><CardTitle>{selected.symbol} Insight</CardTitle><p className="text-sm text-muted-foreground">{quote?.last ?? "—"} USDT · {status}{quote ? " · 北京 " + clock.format(quote.observed_at) : ""}</p></div><Select value={interval} onValueChange={(value) => setInterval(value as Interval)}><SelectTrigger className="w-24"><SelectValue /></SelectTrigger><SelectContent>{(["15m", "1h", "4h", "1d"] as Interval[]).map((value) => <SelectItem key={value} value={value}>{value}</SelectItem>)}</SelectContent></Select></CardHeader><CardContent><ChartContainer config={{ close: { label: "Close", color: "var(--chart-1)" } }} className="h-[340px] w-full"><ResponsiveContainer width="100%" height="100%"><BarChart data={candles} maxBarSize={18} margin={{ left: 8, right: 8, bottom: 8 }}><CartesianGrid vertical={false} /><XAxis dataKey="label" tickLine={false} axisLine={false} minTickGap={40} /><YAxis domain={["dataMin", "dataMax"]} tickLine={false} axisLine={false} orientation="right" tickFormatter={(value: number) => number.format(value)} /><Tooltip content={({ active, payload }) => { const item = payload?.[0]?.payload as Candle | undefined; if (!active || !item) return null; return <div className="rounded-lg border bg-popover px-3 py-2 text-xs shadow-md"><p className="mb-1 font-medium">{item.label}</p><p>开 {number.format(item.openClose[0])}</p><p>高 {number.format(item.high)}</p><p>低 {number.format(item.low)}</p><p>收 {number.format(item.openClose[1])}</p></div> }} /><ReferenceLine y={quote ? Number(quote.last) : undefined} stroke="var(--muted-foreground)" strokeDasharray="2 2" /><Bar dataKey="openClose" shape={(props) => <CandleShape {...props} />}>{candles.map((candle, index) => <Cell key={candle.label + index} />)}</Bar></BarChart></ResponsiveContainer></ChartContainer>{historyError ? <p className="pt-3 text-sm text-destructive">{historyError}</p> : <p className="pt-3 text-xs text-muted-foreground">{historyAt ? "历史数据截至北京 " + clock.format(historyAt) : "正在读取历史数据"} · {bars.length} 根 K 线 · Recharts</p>}</CardContent></Card>}
    </div>
    <aside className="space-y-4 lg:col-span-4"><Card><CardHeader><CardTitle>分析摘要</CardTitle></CardHeader><CardContent className="space-y-4 text-sm"><div className="flex items-center justify-between"><span className="text-muted-foreground">关注资产</span><span className="font-medium tabular-nums">{instruments.length}</span></div><div className="flex items-center justify-between"><span className="text-muted-foreground">行情状态</span><span className={connected ? "text-emerald-500" : "text-muted-foreground"}>{connected ? "已连接" : "连接中"}</span></div><div className="rounded-lg bg-muted/50 p-3 text-muted-foreground">仅展示自选资产和当前选中资产的历史走势。全市场列表、余额和交易表单保留在模板其他页面中。</div></CardContent></Card><Card><CardHeader><CardTitle>当前资产</CardTitle></CardHeader><CardContent>{selected ? <dl className="grid grid-cols-2 gap-3 text-sm"><div><dt className="text-muted-foreground">最新价</dt><dd className="mt-1 font-medium tabular-nums">{quote?.last ?? "—"}</dd></div><div><dt className="text-muted-foreground">24h</dt><dd className="mt-1 font-medium tabular-nums">{change == null ? "—" : (change > 0 ? "+" : "") + change.toFixed(2) + "%"}</dd></div><div><dt className="text-muted-foreground">成交额</dt><dd className="mt-1 font-medium tabular-nums">{quote ? number.format(Number(quote.quote_volume)) : "—"}</dd></div><div><dt className="text-muted-foreground">更新</dt><dd className="mt-1 font-medium tabular-nums">{quote ? clock.format(quote.observed_at) : "—"}</dd></div></dl> : <p className="text-sm text-muted-foreground">选择一个关注资产查看详情。</p>}</CardContent></Card></aside>
  </div>
}
