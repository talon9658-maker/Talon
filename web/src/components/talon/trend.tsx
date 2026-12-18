"use client"

import { Download } from "lucide-react"
import { useEffect } from "react"
import { useApi, useAction } from "@/hooks/use-api"
import { stamp, write } from "@/lib/talon"
import { Bar, CartesianGrid, ComposedChart, Line, XAxis, YAxis } from "recharts"
import { CandleShape, candleRange } from "@/components/crypto/candle-shape"
import { Button } from "@/components/ui/button"
import { ChartContainer, ChartTooltip } from "@/components/ui/chart"
import { loadBars, periods, type Period } from "@/lib/bars"
import { useWorkspace } from "@/hooks/use-workspace"
import { Options } from "./filters"
import type { QuoteProps } from "./quote"

interface CandlesticksProps extends QuoteProps {
  readonly period: Period
  readonly compact?: boolean
  readonly average?: boolean
}

function Candlesticks({ asset, period, compact, average }: CandlesticksProps) {
  const { volume } = useWorkspace()
  const action = useAction()
  const key = asset.id + ":" + period
  const history = useApi(key, 60000, loadBars)
  const { refresh } = history
  useEffect(() => {
    const event = "talon:bars:" + key
    window.addEventListener(event, refresh)
    return () => window.removeEventListener(event, refresh)
  }, [key, refresh])
  const result = history.data
  if (!result) return <p className="text-xs text-muted-foreground">{history.error ?? "正在读取 K 线…"}</p>
  const data = compact ? result.rows.slice(-18) : result.rows
  const price = new Intl.NumberFormat("en-US", { maximumFractionDigits: 12 })
  const axisPrice = new Intl.NumberFormat("en-US", {
    maximumFractionDigits: asset.tick.split(".")[1]?.replace(/0+$/, "").length ?? 0,
  })
  function tick(label: string) {
    if (period.endsWith("m")) return label.slice(11, 16)
    return period.endsWith("H") ? label.slice(5, 16) : label.slice(5, 10)
  }
  return (
    <>
    {data.some((row) => row.openClose) ? <><ChartContainer config={{}} aria-hidden={compact} aria-label={compact ? undefined : asset.symbol + " " + period + " K 线"}
      className={compact ? "h-12 w-full aspect-auto" : "h-60 w-full aspect-auto sm:h-72"}>
      <ComposedChart data={data} accessibilityLayer={!compact} barCategoryGap="15%" barGap="-100%"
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
                <div className="rounded-lg border bg-popover p-3 text-xs text-popover-foreground shadow-md">
                  <p className="mb-2 font-medium">{bar.label} UTC</p>
                  <dl className="grid grid-cols-2 gap-x-3 gap-y-1 text-right [&_dt]:text-left [&_dt]:text-muted-foreground">
                    <dt>开盘</dt><dd>{price.format(open)}</dd>
                    <dt>最高</dt><dd>{price.format(bar.high)}</dd>
                    <dt>最低</dt><dd>{price.format(bar.low)}</dd>
                    <dt>收盘</dt><dd>{price.format(close)}</dd>
                    <dt>成交量</dt><dd>{bar.volume ?? "—"}</dd>
                    {average && <><dt>MA20</dt><dd>{bar.mean == null ? "预热中" : price.format(bar.mean)}</dd></>}
                  </dl>
                </div>
              )
            }} />
        )}
        <Bar dataKey={candleRange} name="K 线" isAnimationActive={false} shape={(props) => <CandleShape {...props} />} />
        {average && <Line dataKey="mean" name="MA20" dot={false} activeDot={false}
          stroke="var(--muted-foreground)" strokeWidth={1.5} isAnimationActive={false} />}
      </ComposedChart>
    </ChartContainer>
    {!compact && volume && <ChartContainer config={{}} aria-label={asset.ticker + " 成交量"} className="h-20 w-full aspect-auto border-t">
      <ComposedChart data={data} barCategoryGap="15%" margin={{ top: 4, right: 1, bottom: 3, left: 9 }}>
        <XAxis hide dataKey="label" />
        <YAxis orientation="right" width={72} tickCount={3} tickLine={false} axisLine={false}
          tickFormatter={new Intl.NumberFormat("en", { notation: "compact" }).format} />
        <Bar dataKey="volume" name={asset.ticker} fill="var(--muted-foreground)" opacity={0.55} isAnimationActive={false} />
        <ChartTooltip isAnimationActive={false} />
      </ComposedChart>
    </ChartContainer>}
    </> : <p className="my-auto text-xs text-muted-foreground">暂无完整 K 线</p>}
    {!compact && <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
      <span>UTC · 已收盘 · 更新于 {stamp(result.asOf)}</span>
      {result.gaps > 0 && <Button variant="outline" size="xs" disabled={action.busy}
        title={stamp(result.from) + " 至 " + stamp(result.to)} onClick={() => action.run(async () => {
          await write("bars/backfill?" + result.query, undefined)
          window.dispatchEvent(new Event("talon:bars:" + key))
        }, "已重新读取历史行情")}><Download />补采 {result.gaps} 段缺口</Button>}
      <span role="status">{action.notice}</span>
    </div>}
    </>
  )
}

export function CandlePreview({ asset }: QuoteProps) {
  const { period } = useWorkspace()
  return <Candlesticks asset={asset} period={period} compact />
}

export function CandleChart({ asset }: QuoteProps) {
  const { period, setPeriod, showAverage, setShowAverage, volume, setVolume } = useWorkspace()
  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Options label="图表周期" options={periods} value={period} onChange={setPeriod} />
        <div className="flex gap-1">
          <Button size="xs" variant={showAverage ? "secondary" : "ghost"} aria-pressed={showAverage}
            onClick={() => setShowAverage(!showAverage)}>MA20</Button>
          <Button size="xs" variant={volume ? "secondary" : "ghost"} aria-pressed={volume} onClick={() => setVolume(!volume)}>成交量</Button>
        </div>
      </div>
      <Candlesticks key={asset.id + period} asset={asset} period={period} average={showAverage} />

    </>
  )
}
