"use client"

import { useListPage } from "./filters"
import Link from "next/link"
import { ArrowRight } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Card } from "@/components/ui/card"
import { useApi } from "@/hooks/use-api"
import { stamp, type Page } from "@/lib/talon"
import { useWorkspace, useMarket } from "@/hooks/use-workspace"
import { cn } from "@/lib/utils"
import { anomalyName, anomalyState } from "@/lib/anomaly"
import { Heading, Panel, split } from "./desk"
import { assetHref, Change, Coin, formatPrice } from "./quote"
import { CandleChart, CandlePreview } from "./trend"
import { WatchDialog } from "./watch-dialog"
import { useState } from "react"

export function WatchDashboard() {
  const { select } = useWorkspace()
  const { watched, current, quotes, error, loading } = useMarket()
  const [showMissingQuotes, setShowMissingQuotes] = useState(false)
  const events = useApi<Page<{ id: string, symbol: string, asset_id: string, kind: string, observed_at: number, phase: string }>>("anomalies", 30000)
  const recent = events.data?.data.filter((event) => watched.some((item) => item.asset_id === event.asset_id)) ?? []
  const page = useListPage("关注资产异动", recent)
  const cards = useListPage("关注币种", watched)
  const quote = current && quotes.get(current.id)
  const live = watched.filter(asset => quotes.get(asset.id)?.quality === "OK")
  const directions = live.map(asset => Number(quotes.get(asset.id)?.change_24h))
  const rising = directions.filter(value => value > 0).length
  const falling = directions.filter(value => value < 0).length
  const overview = [
    ["24h 涨 / 跌", live.length ? rising + " / " + falling : "等待报价"], ["当前选择", current?.symbol ?? "—"],
    ["近期异动", events.data ? recent.length + " 条" : "—"], ["报价质量", !quote ? "暂无报价" : quote.quality !== "OK" ? "已过期" : quote.source === "snapshot" ? "定时核验" : "实时更新"],
  ]
  const visibleAssets = showMissingQuotes ? watched : watched.filter(asset => quotes.has(asset.id))
  const missingQuotes = watched.length - watched.filter(asset => quotes.has(asset.id)).length
  return (
    <>
      <Heading eyebrow="关注资产" title="行情分析看板" note="关注币种的现货价格、24 小时涨跌与近期异动" action={<WatchDialog />} />
      <div className={split}>
        <section aria-label="关注币种行情卡片" className={cn("grid gap-2 sm:gap-3",
          visibleAssets.length === 1 && "grid-cols-1",
          visibleAssets.length === 2 && "grid-cols-2",
          visibleAssets.length === 3 && "grid-cols-2 sm:grid-cols-3",
          visibleAssets.length >= 4 && "grid-cols-2 sm:grid-cols-4 md:grid-cols-2 lg:grid-cols-4",
        )}>
          {!watched.length && <Panel title="关注资产"><p>{error ?? (loading ? "正在读取目录…" : "尚未关注现货资产")}</p><Link href="/markets" className="underline">查看市场监控</Link></Panel>}
          {visibleAssets.filter(asset => cards.rows.some(row => row.id === asset.id)).map((asset) => (
            <button key={asset.id} type="button" aria-pressed={current?.id === asset.id}
              className="group min-w-0 rounded-lg text-left focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
              onClick={() => select(asset.id)}>
              <Card className="h-full justify-between gap-3 rounded-lg p-2 ring-border transition-colors group-aria-pressed:bg-muted/60 group-aria-pressed:ring-foreground/60 hover:bg-muted motion-reduce:transition-none sm:p-4">
                <span className="flex flex-wrap items-center gap-2">
                  <Coin asset={asset} />
                  <span className="text-xs font-semibold sm:text-sm">
                    {asset.ticker}<span className="mt-0.5 block text-[10px] font-normal text-muted-foreground sm:text-xs">{asset.symbol}</span>
                  </span>
                </span>
                <span className="flex flex-wrap items-center justify-between gap-1.5">
                  <strong className="truncate text-sm font-semibold tabular-nums xl:text-base" title={quotes.get(asset.id)?.last}>{formatPrice(quotes.get(asset.id)?.last, asset.tick)} <small className="text-xs font-normal text-muted-foreground">USDT</small></strong>
                  <Change quote={quotes.get(asset.id)} />
                  {quotes.get(asset.id)?.quality === "OK" && quotes.get(asset.id)?.source === "snapshot" && <span className="text-[10px] text-muted-foreground">快照已核验</span>}
                  {quotes.get(asset.id)?.quality !== "OK" && <span className="text-xs text-muted-foreground">{quotes.has(asset.id) ? "报价过期" : "等待报价"}</span>}
                </span>
                <CandlePreview asset={asset} />
                <span className="truncate text-xs text-muted-foreground">{recent.filter(event => event.asset_id === asset.asset_id && event.phase === "triggered").slice(0, 1).map(event =>
                  <span key={event.id} title={stamp(event.observed_at)}>{anomalyName(event.kind)} · {stamp(event.observed_at).slice(-8)}</span>
                ).at(0) ?? "近期异动记录中无触发"}</span>
              </Card>
            </button>
          ))}
          {cards.controls && <div className="col-span-full">{cards.controls}</div>}
          {missingQuotes > 0 && <div className="col-span-full flex items-center justify-between gap-3 text-xs text-muted-foreground">
            <span>{missingQuotes} 个自选币种暂时没有报价</span>
            <Button size="xs" variant="ghost" onClick={() => setShowMissingQuotes(value => !value)}>{showMissingQuotes ? "隐藏无报价" : "显示全部"}</Button>
          </div>}
          {!visibleAssets.length && !!watched.length && <p className="col-span-full py-6 text-center text-sm text-muted-foreground">当前自选币种均暂无报价</p>}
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
          {!!live.length && <div className="flex h-1.5 overflow-hidden rounded bg-muted" title={"平盘 " + (live.length - rising - falling)}>
            <span className="bg-emerald-500" style={{width: rising / live.length * 100 + "%"}} />
            <span className="ml-auto bg-rose-500" style={{width: falling / live.length * 100 + "%"}} />
          </div>}
          <div className="mt-auto flex justify-between border-t pt-2 text-xs text-muted-foreground">
            <span>数据更新</span><span>{stamp(quote?.observed_at)}</span>
          </div>
        </Panel>
        {current ? <PriceChart /> : <Panel title="现货 K 线"><Link href="/system">查看采集状态</Link></Panel>}
        <Panel title="关注资产异动" note="关注币种的近期信号"
          action={<Button nativeButton={false} variant="outline" size="xs" render={<Link href="/radar#anomalies" />}>全部</Button>}>
          <div className="divide-y">
            {page.rows.map((signal) => (
              <article key={signal.id} className="space-y-2 py-4 first:pt-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className={cn("size-2 rounded-full", signal.phase === "triggered" ? "bg-amber-500" : "bg-emerald-500")} />
                  <strong className="text-[13px] font-semibold">{signal.symbol} · {anomalyName(signal.kind)}</strong>
                  <time className="ml-auto text-xs text-muted-foreground">{stamp(signal.observed_at)}</time>
                </div>
                <p className="pl-4 text-xs leading-5 text-muted-foreground">{anomalyState(signal.phase)}</p>
                {signal.phase === "triggered" && <Link className="inline-flex items-center gap-1 pl-4 text-xs font-medium hover:underline" href={"/radar?anomaly=" + signal.id + "#anomalies"}>
                  查看历史证据 <ArrowRight className="size-3.5" />
                </Link>}
              </article>
            ))}
            {page.controls}
            {!recent.length && <p className="text-sm text-muted-foreground">{events.error ?? (events.loading ? "加载中…" : "关注币种暂无近期异动")}</p>}
          </div>
        </Panel>
      </div>
    </>
  )
}

function PriceChart() {
  const { period } = useWorkspace()
  const { current, quotes } = useMarket()
  const quote = quotes.get(current.id)
  return (
    <Card className="min-w-0 rounded-lg px-4 ring-border">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          <Coin asset={current} />
          <div>
            <h2 className="font-semibold"><Link className="hover:underline" href={assetHref(current)}>{current.symbol}</Link></h2>
            <p className="text-xs text-muted-foreground">现货 · {period} · K 线</p>
          </div>
        </div>
        <div className="text-right">
          <strong className="block text-lg font-semibold tabular-nums">{formatPrice(quote?.last, current.tick)} <small className="text-xs font-normal text-muted-foreground">USDT</small></strong>
          <span className="text-xs text-muted-foreground">24h </span><Change quote={quote} />
        </div>
      </div>
      <CandleChart asset={current} />
    </Card>
  )
}
