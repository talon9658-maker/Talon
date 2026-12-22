"use client"

import type { ReactNode } from "react"
import { useActiveTooltipCoordinate, useChartWidth, useIsTooltipActive, usePlotArea } from "recharts"
import type { TooltipContentProps, TooltipValueType } from "recharts"
import { ChartTooltip } from "@/components/ui/chart"

export function candleTooltipLayout(width: number, plotWidth: number, count: number, x: number) {
  const inset = 8
  const tooltipWidth = Math.min(width < 480 ? 176 : 224, Math.max(0, width - inset * 2))
  // Keep the selected candle and at least two adjacent candles on either side clear.
  const clearance = Math.max(24, plotWidth / Math.max(1, count) * 2.5)
  const leftSpace = x - clearance - inset
  const rightSpace = width - x - clearance - inset
  if (Math.max(leftSpace, rightSpace) < tooltipWidth) {
    return {
      placement: "below",
      left: Math.max(inset, Math.min(width - tooltipWidth - inset, x - tooltipWidth / 2)),
      width: tooltipWidth,
    }
  }
  const onLeft = leftSpace > rightSpace
  return {
    placement: onLeft ? "left" : "right",
    left: onLeft ? inset : width - tooltipWidth - inset,
    width: tooltipWidth,
  }
}

export function CandleTooltip({ portal, count, content }: Readonly<{
  portal: HTMLElement | null
  count: number
  content: (props: TooltipContentProps<TooltipValueType, string | number>, layout: ReturnType<typeof candleTooltipLayout>) => ReactNode
}>) {
  const width = useChartWidth() ?? 0
  const plot = usePlotArea()
  const coordinate = useActiveTooltipCoordinate()
  const active = useIsTooltipActive()
  const layout = candleTooltipLayout(width, plot?.width ?? width, count, coordinate?.x ?? width / 2)
  const below = layout.placement === "below"
  if (!portal) return null
  return <ChartTooltip portal={portal} content={props => content(props, layout)} isAnimationActive={false}
    active={below && coordinate ? true : undefined}
    cursor={{ fill: "var(--muted)", fillOpacity: 0.6 }}
    wrapperStyle={{
      display: active && width > 16 ? undefined : "none",
      position: below ? "relative" : "absolute",
      left: layout.left,
      top: below ? undefined : 8,
      marginTop: below ? 8 : undefined,
      width: layout.width,
      pointerEvents: below ? "auto" : "none",
      zIndex: 20,
    }} />
}
