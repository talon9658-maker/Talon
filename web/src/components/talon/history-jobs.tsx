import { useState } from "react"
import { useSearchParams } from "next/navigation"
import { History, Square } from "lucide-react"
import { Button } from "@/components/ui/button"
import { useApi, useAction } from "@/hooks/use-api"
import { useMarket } from "@/hooks/use-workspace"
import { stamp, write } from "@/lib/talon"
import { Panel, LoadState, Status } from "./desk"
import { Options, useListPage } from "./filters"

interface HistoryJob {
  id: string
  state: string
  instrument_id: string
  from: number
  to: number
  next_at: number
  updated_at: number
  retry_at?: number
  error_code?: string
}

interface BarJob extends HistoryJob {
  interval: string
  missing_bars: number
}

export interface TradeReplayJob extends HistoryJob {
  symbol: string
  phase: string
  missing_hours: number
  flow_hours: number
  profile_hours: number
}

const steps = { "1m": 1, "5m": 5, "15m": 15, "1h": 60 }
const day = 86400000
const stateLabels: Record<string, string> = {
  queued: "排队中", running: "运行中", completed: "已完成", partial: "部分完成", failed: "失败", canceled: "已取消",
}
const phaseLabels: Record<string, string> = {
  checking: "检查已有样本", preheating: "读取大单预热数据", downloading: "下载并校验日归档", replaying: "回放聚合成交",
}
const errorLabels: Record<string, string> = {
  archive_missing: "归档缺失或尚未发布", archive_invalid: "归档校验失败", archive_unavailable: "归档暂不可用",
  market_paused: "市场采集已暂停", history_paused: "存储空间保护已暂停补采", bar_source_restricted: "K 线来源访问受限",
  bar_source_failed: "K 线来源暂不可用", history_check_failed: "无法检查存储空间",
}

export function activeHistoryJob(job?: HistoryJob | null) {
  return job?.state === "queued" || job?.state === "running"
}

export function utcDate(at: number) {
  return new Date(at).toISOString().slice(0, 10)
}

export function HistoryJobs({ spotEnabled }: Readonly<{ spotEnabled?: boolean }>) {
  const { instruments, current } = useMarket()
  const focused = useSearchParams().get("tradeJob")
  const [instrument, select] = useState("")
  const [interval, change] = useState<keyof typeof steps>("5m")
  const asset = instruments.find(item => item.id === instrument) ?? current ?? instruments[0]
  const action = useAction()
  const source = useApi<{bars: BarJob[], trades: TradeReplayJob[], spot_enabled: boolean}>("jobs", 3000)
  const enabled = spotEnabled ?? source.data?.spot_enabled
  const rows = [...(source.data?.bars ?? []), ...(source.data?.trades ?? [])].sort((left, right) => {
    const rank = (job: BarJob | TradeReplayJob) => Number("phase" in job && job.id === focused) * 2 + Number(activeHistoryJob(job))
    return rank(right) - rank(left) || right.updated_at - left.updated_at
  })
  const page = useListPage("后台历史任务", rows, focused ?? "")
  const matchingBar = source.data?.bars.some(job => job.instrument_id === asset?.id && job.interval === interval && activeHistoryJob(job))
  return <Panel title="后台历史任务" note="K 线补采 · 近 7 天 / 成交回放 · 近 30 天">
    <div className="flex flex-wrap items-center gap-3">
      <select aria-label="历史交易对" className="rounded-md border bg-background p-2" value={asset?.id ?? ""} onChange={event => select(event.target.value)}>
        {instruments.map(item => <option key={item.id} value={item.id}>{item.symbol}</option>)}
      </select>
      <Options label="采样周期" options={["1m", "5m", "15m", "1h"] as const} value={interval} onChange={change} />
      <Button variant="outline" disabled={!asset || enabled === false || !!matchingBar || action.busy} onClick={() => action.run(async () => {
        if (!asset) return
        const step = steps[interval] * 60000
        const to = Math.floor(Date.now() / step) * step
        const input = { kind: "bar_backfill", instrument_id: asset.id, interval, to, from: to - 7 * day }
        await write("jobs", input, "POST", "history:" + crypto.randomUUID())
        source.refresh()
      }, "已提交 K 线补采任务")}><History />补齐历史</Button>
    </div>
    <LoadState source={source} empty={!rows.length && "暂无历史任务"} />
    <div className="divide-y">
      {page.rows.map(job => {
        const trade = "phase" in job
        const selected = trade && job.id === focused
        const paused = enabled === false && activeHistoryJob(job)
        const symbol = trade ? job.symbol : instruments.find(item => item.id === job.instrument_id)?.symbol ?? job.instrument_id
        const label = trade ? "成交回放" : "K 线补采"
        return <article key={label + job.id} className={"space-y-2 p-2 text-sm " + (selected ? "rounded-lg bg-muted" : "")}>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-2"><strong>{symbol}</strong><span>{label}{!trade && " · " + job.interval}</span>
              <Status tone={job.state === "completed" ? "positive" : "warning"}>{paused ? "采集已暂停" : stateLabels[job.state] ?? job.state}</Status>
            </div>
            {activeHistoryJob(job) && <Button size="xs" variant="outline" disabled={action.busy} onClick={() => action.run(async () => {
              await write((trade ? "jobs/trade-replay/" : "jobs/") + job.id + "/cancel", undefined)
              source.refresh()
            })}><Square />取消任务</Button>}
          </div>
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs tabular-nums text-muted-foreground">
            <progress aria-label={symbol + label + "进度"} value={job.next_at - job.from} max={job.to - job.from} />
            {trade ? <>
              <span>{utcDate(job.from)} 至 {utcDate(job.to - 1)}（UTC）</span>
              <span>已处理 {(job.next_at - job.from) / day} / {(job.to - job.from) / day} 天</span>
              <span>新增大单 {job.flow_hours} 小时 · 成交分布 {job.profile_hours} 小时 · 缺口 {job.missing_hours} 小时</span>
              {!paused && job.phase && <span>{phaseLabels[job.phase]} · {utcDate(job.next_at)}（UTC）</span>}
            </> : <span>缺口 {job.missing_bars} 根</span>}
            {!paused && job.error_code && <span>{errorLabels[job.error_code] ?? job.error_code}</span>}
            {!paused && !!job.retry_at && <span>重试时间 {stamp(job.retry_at)}</span>}
          </div>
        </article>
      })}
    </div>
    {page.controls}
    {action.notice && <span role="status">{action.notice}</span>}
  </Panel>
}
