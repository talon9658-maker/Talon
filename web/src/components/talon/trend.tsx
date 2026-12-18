"use client"

import { useMemo } from "react"
import { Bar, CartesianGrid, ComposedChart, Line, XAxis, YAxis } from "recharts"
import { CandleShape, candleRange } from "@/components/crypto/candle-shape"
import { Button } from "@/components/ui/button"
import { ChartContainer, ChartTooltip } from "@/components/ui/chart"
import { demoCandles, periods, type Period } from "@/data/demo-candles"
import { useWorkspace } from "@/hooks/use-workspace"
import { Options } from "./filters"
import type { QuoteProps } from "./quote"

interface CandlesticksProps extends QuoteProps {
  readonly period: Period
  readonly compact?: boolean
  readonly average?: boolean
}

function Candlesticks({ asset, period, compact, average }: CandlesticksProps) {
  const data = useMemo(() => demoCandles(asset, period, compact ? 18 : 40), [asset, period, compact])
  const price = new Intl.NumberFormat("en-US", {
    minimumFractionDigits: asset.decimals,
    maximumFractionDigits: asset.decimals,
  })
  const tick = (label: string) => period === "1H" ? label.slice(11) : label.slice(5, 10)
  return (
    <ChartContainer config={{}} aria-hidden={compact} aria-label={compact ? undefined : asset.symbol + " " + period + " K 线"}
      className={compact ? "h-12 w-full aspect-auto" : "h-60 w-full aspect-auto sm:h-72"}>
      <ComposedChart data={data} accessibilityLayer={!compact} barCategoryGap="15%"
        margin={{ top: 5, right: 1, bottom: 3, left: 1 }}>
        {!compact && <CartesianGrid vertical={false} strokeDasharray="4 4" />}
        <XAxis hide={compact} dataKey="label" axisLine={false} tickLine={false} tickFormatter={tick}
          interval="preserveStartEnd" minTickGap={28} fontSize={11} />
        <YAxis hide={compact} orientation="right" domain={["dataMin", "dataMax"]} width={72}
          axisLine={false} tickLine={false} tickFormatter={price.format} fontSize={11} />
        {!compact && (
          <ChartTooltip isAnimationActive={false} cursor={{ fill: "var(--muted)", fillOpacity: 0.6 }}
            content={({ active, payload }) => {
              const bar: (typeof data)[number] | undefined = payload?.[0]?.payload
              if (!active || !bar) return null
              const [open, close] = bar.openClose
              return (
                <div className="rounded-lg border bg-popover p-3 text-xs text-popover-foreground shadow-md">
                  <p className="mb-2 font-medium">{bar.label} UTC</p>
                  <dl className="grid grid-cols-2 gap-x-3 gap-y-1 text-right [&_dt]:text-left [&_dt]:text-muted-foreground">
                    <dt>开盘</dt><dd>{price.format(open)}</dd>
                    <dt>最高</dt><dd>{price.format(bar.high)}</dd>
                    <dt>最低</dt><dd>{price.format(bar.low)}</dd>
                    <dt>收盘</dt><dd>{price.format(close)}</dd>
                    {average && <><dt>MA20</dt><dd>{price.format(bar.mean)}</dd></>}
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
  )
}

export function CandlePreview({ asset }: QuoteProps) {
  const { period } = useWorkspace()
  return <Candlesticks asset={asset} period={period} compact />
}

export function CandleChart({ asset }: QuoteProps) {
  const { period, setPeriod, showAverage, setShowAverage } = useWorkspace()
  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Options label="图表周期" options={periods} value={period} onChange={setPeriod} />
        <div className="flex gap-1">
          <Button size="xs" variant={showAverage ? "secondary" : "ghost"} aria-pressed={showAverage}
            onClick={() => setShowAverage(!showAverage)}>MA20</Button>
          <Button size="xs" variant="ghost" disabled>成交量 · 暂无样例</Button>
        </div>
      </div>
      <Candlesticks asset={asset} period={period} average={showAverage} />
      <p className="text-xs text-muted-foreground">模拟 K 线 · {period} · UTC · USDT</p>
    </>
  )
}
