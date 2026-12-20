"use client"

import { ChevronLeft, ChevronRight, ChevronsRight, RefreshCw, ZoomIn, ZoomOut } from "lucide-react"
import { useCallback, useEffect, useState } from "react"
import { anomalyName } from "@/lib/anomaly"
import { useApi } from "@/hooks/use-api"
import { useChartStream } from "@/hooks/use-market"
import { stamp } from "@/lib/talon"
import { Bar, CartesianGrid, ComposedChart, Line, ReferenceDot, XAxis, YAxis } from "recharts"
import { CandleShape, candleRange } from "@/components/crypto/candle-shape"
import { Button } from "@/components/ui/button"
import { ChartContainer, ChartTooltip } from "@/components/ui/chart"
import { formingCandle, liveWindows, loadBars, periods, steps, streamCandle, type BarResponse, type Period } from "@/lib/bars"
import { useWorkspace } from "@/hooks/use-workspace"
import { gain, loss } from "./desk"
import { Options } from "./filters"
import type { QuoteProps } from "./quote"

interface CandlesticksProps extends QuoteProps {
  readonly focus?: number
  readonly period: Period
  readonly compact?: boolean
  readonly average?: boolean
  readonly ema?: boolean
  readonly bands?: boolean
  readonly events?: { observed_at: number, kind: string }[]
}

const durations: Record<Period, string> = {
  "5m": "5 分钟", "15m": "15 分钟", "1H": "1 小时", "4H": "4 小时", "1D": "1 天", "1W": "1 周",
}

function candleChange(open: number, close: number) {
  if (open <= 0 || !Number.isFinite(close)) return null
  const change = (close - open) / open * 100
  const sign = change > 0 ? "+" : change < 0 ? "-" : ""
  const magnitude = Math.abs(change)
  const value = magnitude > 0 && magnitude < .01 ? magnitude.toPrecision(2) : magnitude.toFixed(2)
  return { amount: close - open, text: sign + value + "%", color: change > 0 ? gain : change < 0 ? loss : "text-muted-foreground" }
}

function countdown(milliseconds: number) {
  const seconds = Math.max(0, Math.ceil(milliseconds / 1000))
  const days = Math.floor(seconds / 86400)
  const clock = [Math.floor(seconds / 3600) % 24, Math.floor(seconds / 60) % 60, seconds % 60]
    .map(value => String(value).padStart(2, "0")).join(":")
  return (days ? days + " 天 " : "") + clock
}

function useBarHistory(key: string, boundary: number, count: number) {
  // Keep the previous closed candles visible while the next period loads.
  const loadHistory = useCallback((path: string, signal: AbortSignal) => loadBars(path, signal, boundary, count), [boundary, count])
  const history = useApi(key, 60000, loadHistory)
  const { refresh } = history
  useEffect(() => {
    const event = "talon:bars:" + key
    window.addEventListener(event, refresh)
    return () => window.removeEventListener(event, refresh)
  }, [key, refresh])
  return history
}

function Candlesticks({ asset, period, compact, average, ema, bands, events, focus }: CandlesticksProps) {
  const { volume } = useWorkspace()
  const key = asset.id + ":" + period
  const [now, setNow] = useState(Date.now)
  const [count, setCount] = useState(compact ? 18 : 120)
  const [historyEnd, setHistoryEnd] = useState<number | null>(() => {
    if (!focus || focus > now) return null
    const end = liveWindows(asset.id, period, focus - 1).end
    return end <= liveWindows(asset.id, period, now).from ? end : null
  })
  const snapshot = useChartStream(compact || asset.kind !== "SPOT" ? null : asset.id, period)
  useEffect(() => {
    const tick = () => setNow(Date.now())
    const timer = window.setInterval(tick, compact ? 5000 : 1000)
    document.addEventListener("visibilitychange", tick)
    return () => {
      window.clearInterval(timer)
      document.removeEventListener("visibilitychange", tick)
    }
  }, [compact])
  const windowTimes = liveWindows(asset.id, period, now)
  const end = historyEnd ?? windowTimes.from
  const step = steps[period]
  const stride = count / 2 * step
  const history = useBarHistory(key, end, count)
  const pushed = streamCandle(snapshot, windowTimes.from, now)
  const fallback = !pushed && !historyEnd
  const hours = useApi<BarResponse>(fallback ? windowTimes.hours : null, 60000)
  const minutes = useApi<BarResponse>(fallback ? windowTimes.minutes : null, 5000)
  const live = historyEnd ? null : pushed ?? formingCandle(windowTimes, now, hours.data, minutes.data)
  const result = history.data
  const pending = result && (result.to !== end || result.rows.length !== count)
  const rows = result && (result.to === end || (!historyEnd && result.to === end - step)) ? result.rows : []
  const data = (live ? [...rows, live] : rows).slice(-count).map(row => ({
    ...row,
    forming: row === live,
    change: row.openClose && candleChange(row.openClose[0], row.openClose[1]),
    signals: events?.filter(event => event.observed_at > row.time && event.observed_at <= row.time + step).map(event => anomalyName(event.kind)),
  }))
  const latest = data.findLast(row => row.openClose)
  const closedAt = latest && stamp(latest.time + step).slice(0, 16)
  const quantity = new Intl.NumberFormat("zh-CN", { maximumFractionDigits: 12 })
  const axisPrice = new Intl.NumberFormat("en-US", {
    maximumFractionDigits: asset.tick.split(".")[1]?.replace(/0+$/, "").length ?? 0,
  })
  const price = (value: number) => axisPrice.format(value) + " USDT"
  const signedPrice = (value: number) => (value > 0 ? "+" : "") + price(value)
  const volumeLabel = (value: number) => quantity.format(value) + " " + asset.ticker
  const duration = durations[period]
  function tick(label: string) {
    if (period.endsWith("m") && count * step < 86_400_000) return label.slice(11, 16)
    if (period === "1W") return label.slice(0, 10)
    return period === "1D" ? label.slice(5, 10) : label.slice(5, 16)
  }
  return (
    <>
    {!compact && <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-xs tabular-nums">
      <span>北京时间 {stamp(now).slice(11)}</span>
      {historyEnd ? <span>历史区间 · 截至 {stamp(end).slice(0, 16)}</span> : <span>本周期距收盘 {countdown(windowTimes.end - now)}</span>}
    </div>}
    {latest ? <>
    {latest?.change && latest.openClose && <div className="flex flex-wrap items-center justify-between gap-1 text-xs tabular-nums">
      <span className="text-muted-foreground" title={closedAt + " 北京时间" + (live ? "预计收盘" : "收盘")}>
        {compact ? duration + (live ? "形成中" : "已收盘") : "每根 " + duration + " · 价格（USDT）"}
      </span>
      <strong className={latest.change.color}>
        {!compact && "单根涨跌 " + signedPrice(latest.change.amount) + " / "}{latest.change.text}
      </strong>
      {!compact && <span className="flex w-full flex-wrap justify-between gap-1 text-muted-foreground">
        <span>{live ? "形成中 · 预计收盘" : historyEnd ? "区间末根收盘" : "最近收盘"} {closedAt}</span>
        <span>{live ? "最新价" : "收盘价"} {price(latest.openClose[1])}</span>
      </span>}
    </div>}
    <ChartContainer config={{}} aria-hidden={compact} aria-label={compact ? undefined : asset.symbol + " 每根 " + duration + " K 线，价格单位 USDT"}
      className={compact ? "h-12 w-full aspect-auto" : "h-60 w-full aspect-auto sm:h-72"}>
      <ComposedChart data={data} accessibilityLayer={!compact} barCategoryGap={count > 120 ? "8%" : "15%"} barGap="-100%"
        margin={{ top: 5, right: 1, bottom: 3, left: compact ? 1 : 9 }}>
        {!compact && <CartesianGrid vertical={false} strokeDasharray="4 4" />}
        <XAxis hide={compact} dataKey="label" axisLine={false} tickLine={false} tickFormatter={tick}
          interval="preserveStartEnd" minTickGap={28} fontSize={11} tick={{ dx: 8 }} />
        <YAxis hide={compact} orientation="right" domain={["dataMin", "dataMax"]} width={72}
          axisLine={false} tickLine={false} tickFormatter={axisPrice.format} fontSize={11} />
        {!compact && (
          <ChartTooltip isAnimationActive={false} cursor={{ fill: "var(--muted)", fillOpacity: 0.6 }}
            content={({ active, payload }) => {
              const bar: (typeof data)[number] | undefined = payload?.[0]?.payload
              if (!active || !bar?.openClose) return null
              const [open, close] = bar.openClose
              return (
                <div className="max-w-[min(18rem,75vw)] rounded-lg border bg-popover p-3 text-xs text-popover-foreground tabular-nums shadow-md">
                  <p className="mb-1 font-medium">{duration} · {bar.forming ? "形成中" : "已收盘"} · 北京时间</p>
                  <p>开盘 {bar.label}</p>
                  <p className="mb-2">{bar.forming ? "预计收盘" : "收盘"} {stamp(bar.time + step).slice(0, 16)}</p>
                  <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 text-right [&_dt]:text-left [&_dt]:text-muted-foreground">
                    <dt>开盘</dt><dd>{price(open)}</dd>
                    <dt>最高</dt><dd>{price(bar.high)}</dd>
                    <dt>最低</dt><dd>{price(bar.low)}</dd>
                    <dt>{bar.forming ? "最新价" : "收盘"}</dt><dd>{price(close)}</dd>
                    <dt>涨跌额</dt><dd className={bar.change?.color}>{bar.change && signedPrice(bar.change.amount)}</dd>
                    <dt>涨跌幅</dt><dd className={bar.change?.color}>{bar.change?.text ?? "暂无"}</dd>
                    <dt>成交量</dt><dd>{bar.volume == null ? "—" : volumeLabel(bar.volume)}</dd>
                    {average && !bar.forming && <><dt>均线 MA20</dt><dd>{bar.mean == null ? "预热中" : price(bar.mean)}</dd></>}
                    {ema && bar.ema != null && <><dt>指数均线 EMA20</dt><dd>{price(bar.ema)}</dd></>}
                    {bands && bar.upper != null && bar.lower != null && <><dt>布林带上轨</dt><dd>{price(bar.upper)}</dd><dt>布林带下轨</dt><dd>{price(bar.lower)}</dd></>}
                  </dl>
                  {!!bar.signals?.length && <p className="mt-2">{bar.signals.join(" · ")}</p>}
                </div>
              )
            }} />
        )}
        <Bar dataKey={candleRange} name="K 线" minPointSize={1} isAnimationActive={false} shape={(props) => <CandleShape {...props} />} />
        {average && <Line dataKey="mean" name="MA20" dot={false} activeDot={false}
          stroke="var(--muted-foreground)" strokeWidth={1.5} isAnimationActive={false} />}
        {ema && <Line dataKey="ema" stroke="var(--foreground)" strokeDasharray="5 3" dot={false} isAnimationActive={false} />}
        {bands && ["upper", "lower"].map(key => <Line key={key} dataKey={key} stroke="var(--color-amber-500)" strokeWidth={1} dot={false} isAnimationActive={false} />)}
        {data.map(row => row.openClose && !!row.signals?.length && <ReferenceDot key={row.label} x={row.label} y={row.high} r={4} fill="var(--color-amber-500)" stroke="var(--background)" />)}
      </ComposedChart>
    </ChartContainer>
    {!compact && volume && <>
    <div className="flex flex-wrap justify-between gap-1 text-xs text-muted-foreground tabular-nums">
      <span>每根成交量（{asset.ticker}）</span>
      {latest?.volume != null && <span>最近一根 {volumeLabel(latest.volume)}</span>}
    </div>
    <ChartContainer config={{}} aria-label={asset.ticker + " 成交量"} className="h-20 w-full aspect-auto border-t">
      <ComposedChart data={data} barCategoryGap="15%" margin={{ top: 4, right: 1, bottom: 3, left: 9 }}>
        <XAxis hide dataKey="label" />
        <YAxis orientation="right" width={72} tickCount={3} tickLine={false} axisLine={false}
          tickFormatter={new Intl.NumberFormat("zh-CN", { notation: "compact" }).format} />
        <Bar dataKey="volume" name={asset.ticker} fill="var(--muted-foreground)" opacity={0.55} isAnimationActive={false} />
        <ChartTooltip isAnimationActive={false} labelFormatter={label => label + " 北京时间开盘"}
          formatter={value => [volumeLabel(Number(value)), "成交量"]} />
      </ComposedChart>
    </ChartContainer></>}
    </> : <p className={compact ? "my-auto text-xs text-muted-foreground" : "grid h-60 place-items-center text-xs text-muted-foreground sm:h-72"}>
      {history.error ?? (history.loading || pending ? "正在读取 K 线…" : "暂无完整 K 线")}
    </p>}
    {!compact && <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
      <span className="tabular-nums">{historyEnd ? "历史数据" : live ? (pushed ? "实时推送 · " : "实时快照 · ") + stamp(live.observed).slice(11) : "等待实时数据"}</span>
      <div role="group" aria-label="K 线显示范围" className="flex items-center gap-1 text-foreground">
        <Button size="icon-xs" variant="ghost" title="查看更早行情" aria-label="查看更早行情" disabled={pending || end <= (count + 19) * step + stride} onClick={() => setHistoryEnd(end - stride)}><ChevronLeft /></Button>
        <Button size="icon-xs" variant="ghost" title="缩小" aria-label="缩小" disabled={count >= 240} onClick={() => setCount(count * 2)}><ZoomOut /></Button>
        <span className="w-14 text-center tabular-nums">{pending ? "加载中" : count + " 根"}</span>
        <Button size="icon-xs" variant="ghost" title="放大" aria-label="放大" disabled={count <= 30} onClick={() => setCount(count / 2)}><ZoomIn /></Button>
        <Button size="icon-xs" variant="ghost" title="查看较新行情" aria-label="查看较新行情" disabled={!historyEnd || pending} onClick={() => setHistoryEnd(end + stride >= windowTimes.from ? null : end + stride)}><ChevronRight /></Button>
        <Button size="xs" variant="ghost" disabled={!historyEnd} onClick={() => setHistoryEnd(null)}><ChevronsRight />最新</Button>
      </div>
      {(history.loading || pending) && live && <span role="status">正在读取历史 K 线…</span>}
      {history.error && live && <span role="status">{history.error}</span>}
      {result && result.gaps > 0 && <span role="status">{result.warning || "历史数据仍有 " + result.gaps + " 段缺口"}</span>}
      {(result?.warning || history.error) && <Button variant="outline" size="xs"
        onClick={() => window.dispatchEvent(new Event("talon:bars:" + key))}><RefreshCw />重试</Button>}
    </div>}
    </>
  )
}

export function CandlePreview({ asset }: QuoteProps) {
  const { period } = useWorkspace()
  return <Candlesticks asset={asset} period={period} compact />
}

export function CandleChart({ asset, events, focus }: QuoteProps & Pick<CandlesticksProps, "events" | "focus">) {
  const [ema, setEma] = useState(false)
  const [bands, setBands] = useState(false)
  const { period, setPeriod, showAverage, setShowAverage, volume, setVolume } = useWorkspace()
  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Options label="图表周期" options={periods} value={period} onChange={setPeriod} />
        <div className="flex flex-wrap gap-1">
          <Button size="xs" variant={showAverage ? "secondary" : "ghost"} aria-pressed={showAverage}
            onClick={() => setShowAverage(!showAverage)}>MA20</Button>
          <Button size="xs" variant={ema ? "secondary" : "ghost"} aria-pressed={ema} onClick={() => setEma(!ema)}>EMA20</Button>
          <Button size="xs" variant={bands ? "secondary" : "ghost"} aria-pressed={bands} onClick={() => setBands(!bands)}>布林带</Button>
          <Button size="xs" variant={volume ? "secondary" : "ghost"} aria-pressed={volume} onClick={() => setVolume(!volume)}>成交量</Button>
        </div>
      </div>
      <Candlesticks key={asset.id + period} asset={asset} period={period} average={showAverage} ema={ema} bands={bands} events={events} focus={focus} />

    </>
  )
}
