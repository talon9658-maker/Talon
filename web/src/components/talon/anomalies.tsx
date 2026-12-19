"use client"

import { useSearchParams } from "next/navigation"
import Link from "next/link"
import { Suspense } from "react"
import { useApi } from "@/hooks/use-api"
import { anomalyBasis, anomalyName, anomalyReading, anomalyState } from "@/lib/anomaly"
import { stamp, type Page } from "@/lib/talon"
import { Evidence, LoadState, Panel, split } from "./desk"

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

export function Anomalies() {
  return <Suspense><History /></Suspense>
}

function History() {
  const events = useApi<Page<Anomaly>>("anomalies", 30000)
  const triggers = events.data?.data.filter((event) => event.phase === "triggered") ?? []
  const id = useSearchParams().get("anomaly") ?? triggers[0]?.id
  const selected = triggers.find((item) => item.id === id)
  const path = id && /^\d+$/.test(id) ? "anomalies/" + id : null
  const frozen = useApi<{ data: Analysis }>(path && path + "/analysis")
  const follow = useApi<{ data: Followup }>(path && path + "/followup", 60000)
  const sample = frozen.data?.data
  const later = follow.data?.data
  return <div className={split} id="anomalies">
    <Panel title="近期异动" note="最近 100 条记录中的触发事件">
      <LoadState source={events} empty={!triggers.length && "暂无触发记录"} />
      <div className="max-h-96 divide-y overflow-auto">
        {triggers.map((event) => <Link key={event.id} href={"/radar?anomaly=" + event.id + "#anomalies"}
          aria-current={event.id === id} className="flex flex-wrap justify-between gap-2 p-3 hover:bg-muted aria-current:bg-muted">
          <strong>{event.symbol} · {anomalyName(event.kind)}</strong><time className="tabular-nums">{stamp(event.observed_at)}</time>
        </Link>)}
      </div>
    </Panel>
    <Panel title="历史证据" note={selected ? selected.symbol + " · " + anomalyName(selected.kind) : id}>
      {selected && <div>
        <Evidence items={[["触发值 / 阈值", anomalyReading(selected)]]} />
        <p className="text-xs leading-5 text-muted-foreground">{anomalyBasis(selected.kind)}</p>
      </div>}
      <LoadState source={frozen} empty={!path && "暂无冻结样本"} />
      {sample && <Evidence items={[["净成交额", sample.trade_net ?? "—"], ["持仓量", sample.oi_quantity ?? "—"],
        ["成交覆盖", sample.trade_coverage + " / 5 分钟"], ["盘口状态", anomalyState(sample.depth_status)]]} />}
      <LoadState source={follow} />
      {later && <Evidence items={[["追踪状态", anomalyState(later.status)], ["采样时间", stamp(later.captured_at)],
        ["K 线覆盖", later.bar_coverage], ["区间变化", later.return_ratio ? (Number(later.return_ratio) * 100).toFixed(2) + "%" : "—"]]} />}
    </Panel>
  </div>
}
