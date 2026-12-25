"use client"

import Link from "next/link"
import { Button, buttonVariants } from "@/components/ui/button"
import { indicatorOptions, maxIndicators, useChartIndicators } from "@/hooks/use-chart-indicators"
import { Heading, Panel } from "./desk"

export function IndicatorSettings() {
  const { indicators, toggleIndicator, resetIndicators } = useChartIndicators()

  return <>
    <Heading title="指标配置" note="选择「币种分析 → 价格 K 线」中默认显示的指标。" action={
      <Link href="/assets" className={buttonVariants({ variant: "outline" })}>打开币种分析</Link>
    } />
    <Panel title="K 线显示指标" note={"最多选择 " + maxIndicators + " 项，设置自动保存到当前浏览器。"} action={
      <Button variant="outline" size="sm" onClick={resetIndicators}>恢复默认</Button>
    }>
      <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
        {indicatorOptions.map(({ key, label }) => {
          const checked = indicators.includes(key)
          return <label key={key} className="flex min-h-10 items-center gap-2 rounded-md border px-3 py-2 text-sm has-[:checked]:bg-muted has-[:disabled]:text-muted-foreground">
            <input type="checkbox" checked={checked} disabled={!checked && indicators.length >= maxIndicators}
              onChange={() => toggleIndicator(key)} />
            {label}
          </label>
        })}
      </div>
      <p role="status" className="text-xs text-muted-foreground">已选 {indicators.length} / {maxIndicators} 项</p>
    </Panel>
  </>
}
