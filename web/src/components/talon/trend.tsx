"use client"

import { useId } from "react"
import { Area, CartesianGrid, ComposedChart, Line, XAxis, YAxis } from "recharts"
import { ChartContainer } from "@/components/ui/chart"
import { cn } from "@/lib/utils"
import { gain, loss } from "./desk"
import type { QuoteProps } from "./quote"

interface TrendProps extends QuoteProps {
  readonly compact?: boolean
  readonly average?: boolean
  readonly period?: string
}

const windows: Record<string, number> = { "1H": 32, "4H": 56, "1D": 72, "1W": 96 }

export function Trend({ asset, compact, average, period = "4H" }: TrendProps) {
  const fill = useId()
  const points = asset.trend.map((value, index, series) => ({
    value,
    mean: index < 19 ? null : series.slice(index - 19, index + 1).reduce((sum, n) => sum + n, 0) / 20,
  }))
  const data = compact ? points : points.slice(-windows[period])
  return (
    <ChartContainer config={{}} aria-hidden={compact} aria-label={compact ? undefined : asset.symbol + " 示意走势"}
      className={cn("w-full aspect-auto", compact ? "h-10" : "h-56 sm:h-72", asset.rising ? gain : loss)}>
      <ComposedChart data={data} accessibilityLayer={!compact} margin={{ top: 4, right: 1, bottom: 2, left: 1 }}>
        <defs>
          <linearGradient id={fill} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor="currentColor" stopOpacity={0.2} />
            <stop offset="100%" stopColor="currentColor" stopOpacity={0} />
          </linearGradient>
        </defs>
        {!compact && <CartesianGrid strokeDasharray="4 4" />}
        {!compact && <XAxis hide />}
        <YAxis hide domain={["dataMin", "dataMax"]} />
        <Area dataKey="value" name="示意走势" type="monotone" stroke="currentColor" strokeWidth={compact ? 1.5 : 2}
          fill={"url(#" + fill + ")"} isAnimationActive={false} />
        {average && <Line dataKey="mean" name="MA20" dot={false} stroke="var(--muted-foreground)"
          strokeDasharray="5 4" isAnimationActive={false} />}
      </ComposedChart>
    </ChartContainer>
  )
}
