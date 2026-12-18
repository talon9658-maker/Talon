"use client"

import Link from "next/link"
import { ArrowRight } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Card } from "@/components/ui/card"
import { signals } from "@/data/mockData"
import { useWorkspace } from "@/hooks/use-workspace"
import { cn } from "@/lib/utils"
import { Heading, Panel, split } from "./desk"
import { Options } from "./filters"
import { Change, Coin } from "./quote"
import { Trend } from "./trend"
import { WatchDialog } from "./watch-dialog"

export function WatchDashboard() {
  const { watched, select, current, watchlist } = useWorkspace()
  const recent = signals.filter(({ id }) => watchlist.includes(id))
  const overview = [
    ["关注币种", watched.length + " 个"], ["当前选择", current.symbol],
    ["近期异动", recent.length + " 条"], ["报价质量", "示意状态"],
  ]
  return (
    <>
      <Heading eyebrow="关注资产" title="行情分析看板" note="关注币种的现货价格、24 小时涨跌与近期异动" action={<WatchDialog />} />
      <div className={split}>
        <section aria-label="关注币种行情卡片" className={cn("grid gap-2 sm:gap-3",
          watched.length === 1 && "grid-cols-1",
          watched.length === 2 && "grid-cols-2",
          watched.length === 3 && "grid-cols-3",
          watched.length === 4 && "grid-cols-2 sm:grid-cols-4 md:grid-cols-2 lg:grid-cols-4",
        )}>
          {watched.map((asset) => (
            <button key={asset.id} type="button" aria-pressed={current.id === asset.id}
              className="group min-w-0 rounded-lg text-left focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
              onClick={() => select(asset.id)}>
              <Card className="h-full justify-between gap-3 rounded-lg p-2 ring-border transition-colors group-aria-pressed:bg-muted/60 group-aria-pressed:ring-foreground/60 hover:bg-muted motion-reduce:transition-none sm:p-4">
                <span className="flex flex-wrap items-center gap-2">
                  <Coin asset={asset} />
                  <span className="text-xs font-semibold sm:text-sm">
                    {asset.name}<span className="mt-0.5 block text-[10px] font-normal text-muted-foreground sm:text-xs">{asset.symbol}</span>
                  </span>
                </span>
                <span className="flex flex-wrap items-center justify-between gap-1.5">
                  <strong className="text-xs font-semibold min-[390px]:text-sm sm:text-lg">{asset.price}</strong>
                  <Change asset={asset} />
                </span>
                <Trend asset={asset} compact />
              </Card>
            </button>
          ))}
        </section>
        <Panel title="关注概览" note="当前观察范围" className="gap-3">
          <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4 xl:grid-cols-2">
            {overview.map(([label, value]) => (
              <div key={label}>
                <dt className="text-xs text-muted-foreground">{label}</dt>
                <dd className="mt-1 text-[13px] font-semibold">{value}</dd>
              </div>
            ))}
          </dl>
          <div className="mt-auto flex justify-between border-t pt-2 text-xs text-muted-foreground">
            <span>数据更新</span><span>静态样例 · 12:40</span>
          </div>
        </Panel>
        <PriceChart />
        <Panel title="关注资产异动" note="关注币种的近期信号"
          action={<Button nativeButton={false} variant="outline" size="xs" render={<Link href="/alerts" />}>全部</Button>}>
          <div className="divide-y">
            {recent.map((signal) => (
              <article key={signal.id} className="space-y-2 py-4 first:pt-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className={cn("size-2 rounded-full", signal.priority === "P1" ? "bg-amber-500" : "bg-emerald-500")} />
                  <strong className="text-[13px] font-semibold">{signal.id.toUpperCase()}USDT · {signal.title}</strong>
                  <time className="ml-auto text-xs text-muted-foreground">{signal.time}</time>
                </div>
                <p className="pl-4 text-xs leading-5 text-muted-foreground">{signal.detail}</p>
                <Link className="inline-flex items-center gap-1 pl-4 text-xs font-medium hover:underline" href={"/research#" + signal.id}>
                  查看历史证据 <ArrowRight className="size-3.5" />
                </Link>
              </article>
            ))}
            {!recent.length && <p className="text-sm text-muted-foreground">关注币种暂无近期异动</p>}
          </div>
        </Panel>
      </div>
    </>
  )
}

function PriceChart() {
  const { current, period, setPeriod, showAverage, setShowAverage } = useWorkspace()
  return (
    <Card className="min-w-0 rounded-lg px-4 ring-border">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          <Coin asset={current} />
          <div>
            <h2 className="font-semibold"><Link className="hover:underline" href={"/assets/" + current.id}>{current.name} · {current.symbol}</Link></h2>
            <p className="text-xs text-muted-foreground">现货 · {period} · 行情走势</p>
          </div>
        </div>
        <div className="text-right">
          <strong className="block text-lg font-semibold">{current.price}</strong>
          <span className="text-xs text-muted-foreground">24h </span><Change asset={current} />
        </div>
      </div>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Options label="图表周期" options={["1H", "4H", "1D", "1W"]} value={period} onChange={setPeriod} />
        <div className="flex gap-1">
          <Button size="xs" variant={showAverage ? "secondary" : "ghost"} aria-pressed={showAverage}
            onClick={() => setShowAverage(!showAverage)}>MA20</Button>
          <Button size="xs" variant="ghost" disabled>成交量 · 暂无样例</Button>
        </div>
      </div>
      <Trend asset={current} average={showAverage} period={period} />
      <p className="text-xs text-muted-foreground">示意走势 · {period} 观察窗口</p>
    </Card>
  )
}
