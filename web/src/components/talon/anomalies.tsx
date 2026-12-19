"use client"

import { useRouter, useSearchParams } from "next/navigation"
import Link from "next/link"
import { Suspense, useState } from "react"
import { useApi } from "@/hooks/use-api"
import { anomalyBasis, anomalyName, anomalyReading, anomalyState } from "@/lib/anomaly"
import { stamp, pages } from "@/lib/talon"
import { Evidence, LoadState, Panel } from "./desk"
import { Sheet, SheetContent, SheetTitle } from "@/components/ui/sheet"
import { Episodes } from "./episodes"
import { Options, useListPage } from "./filters"

export interface Anomaly {
  instrument_id: string
  market: string
  id: string
  symbol: string
  kind: string
  observed_at: number
  phase: string
  value: number
  threshold: number
}

interface Analysis {
  event: Anomaly
  trade_net?: string
  oi_quantity?: string
  depth_status: string
  trade_coverage: number
}

interface Followup {
  status: string
  return_ratio?: string
  bar_coverage: number
  captured_at?: number
}

interface TimelineEvent { id: string, kind: string, label: string, available_at: number }
interface HistoryProps { events: Anomaly[], error?: string }

export function Anomalies(props: Readonly<HistoryProps>) {
  return <Suspense><History {...props} /></Suspense>
}

const kinds: Record<string,string> = { 新闻: "news", 日历: "calendar", 信号: "signal" }

function History({events, error}: Readonly<HistoryProps>) {
  const [filter, setFilter] = useState("全部")
  const router = useRouter()
  const timeline = useApi(
    filter === "全部" || kinds[filter] ? "episodes?limit=100&kind=" + (kinds[filter] ?? "") : null, 60000, pages<TimelineEvent>)
  const triggers = events.filter(event => event.phase === "triggered")
  const id = useSearchParams().get("anomaly")
  const path = id && /^\d+$/.test(id) ? "anomalies/" + id : null
  const frozen = useApi<{ data: Analysis }>(path && path + "/analysis")
  const follow = useApi<{ data: Followup }>(path && path + "/followup", 60000)
  const sample = frozen.data?.data
  const selected = sample?.event ?? triggers.find(item => item.id === id)
  const later = follow.data?.data
  const items = triggers.map(event => ({
    id: event.id, time: event.observed_at, label: event.symbol + " · " + anomalyName(event.kind),
    category: event.kind === "volume_spike" ? "成交" : event.kind.includes("price") ? "价格" : "合约",
    href: "/radar?anomaly=" + event.id + "#anomalies", reading: anomalyReading(event),
  })).filter(item => filter === "全部" || filter === item.category)
  for (const event of timeline.data ?? []) {
    const category = Object.keys(kinds).find(key => kinds[key] === event.kind)
    if (!category) continue
    items.push({id:event.id, time:event.available_at, label:event.label, category, reading:"",
      href:event.kind === "news" ? "/news" : event.kind === "calendar" ? "/calendar" : "/research?signal=" + event.id})
  }
  items.sort((a,b) => b.time-a.time)
  const page = useListPage("市场动态", items, filter)
  return <div id="anomalies" className="min-w-0">
    <Panel title="市场动态" note="近期触发与 24 小时情报" action={
      <Options label="动态分类" options={["全部", "价格", "成交", "合约", "新闻", "日历", "信号"]} value={filter} onChange={setFilter} />
    }>
      {error && <p role="alert">{error}</p>}
      <LoadState source={timeline} empty={!items.length && "暂无相关动态"} />
      <div className="divide-y text-sm">
        {page.rows.map(item => <Link key={item.category + item.id} href={item.href} scroll={false}
          className="flex flex-wrap items-center gap-3 px-1 py-3 hover:bg-muted">
          <time className="text-xs tabular-nums text-muted-foreground">{stamp(item.time)}</time>
          <span className="text-xs text-muted-foreground">{item.category}</span>
          <span className="min-w-32 flex-1 wrap-anywhere font-medium">{item.label}</span>
          <span className="tabular-nums">{item.reading}</span>
        </Link>)}
      </div>
      {page.controls}
      <Episodes />
    </Panel>
    <Sheet open={!!path} onOpenChange={open => { if (!open) router.replace("/radar#anomalies", {scroll:false}) }}>
      <SheetContent className="w-full gap-3 overflow-y-auto p-5 sm:max-w-md">
      <SheetTitle className="pr-8">{selected ? selected.symbol + " · " + anomalyName(selected.kind) : "历史证据"}</SheetTitle>
      {selected && <div>
        <time className="text-xs text-muted-foreground">{stamp(selected.observed_at)}</time>
        <Evidence items={[["触发值 / 阈值", anomalyReading(selected)]]} />
        <p className="text-xs leading-5 text-muted-foreground">{anomalyBasis(selected.kind)}</p>
      </div>}
      <LoadState source={frozen} empty={!path && "暂无冻结样本"} />
      {sample && <Evidence items={[["净成交额", sample.trade_net ?? "—"], ["持仓量", sample.oi_quantity ?? "—"],
        ["成交覆盖", sample.trade_coverage + " / 5 分钟"], ["盘口状态", anomalyState(sample.depth_status)]]} />}
      <LoadState source={follow} />
      {later && <Evidence items={[["追踪状态", anomalyState(later.status)], ["采样时间", stamp(later.captured_at)],
        ["K 线覆盖", later.bar_coverage], ["区间变化", later.return_ratio ? (Number(later.return_ratio) * 100).toFixed(2) + "%" : "—"]]} />}
      {selected?.market === "SPOT" && <Link className="text-sm underline" href={"/assets?instrument=" + selected.instrument_id}>进入币种分析</Link>}
      </SheetContent>
    </Sheet>
  </div>
}
