import { useEffect, useState } from "react"
import { History, Square } from "lucide-react"
import { Button } from "@/components/ui/button"
import { useApi, useAction } from "@/hooks/use-api"
import { useMarket } from "@/hooks/use-workspace"
import { stamp, write } from "@/lib/talon"
import { Panel, LoadState } from "./desk"
import { Options } from "./filters"

interface Job {
  state: string
  instrument_id: string
  interval: string
  from: number
  to: number
  next_at: number
  missing_bars: number
  retry_at?: number
  error_code?: string
}
const steps = { "1m": 1, "5m": 5, "15m": 15, "1h": 60 }
const key = "talon-history-job"

export function HistoryJobs() {
  const { instruments, current } = useMarket()
  const [id, setId] = useState("")
  const [instrument, select] = useState("")
  const [interval, change] = useState<keyof typeof steps>("5m")
  const asset = instruments.find(item => item.id === instrument) ?? current ?? instruments[0]
  const action = useAction()
  const status = useApi<{data: Job}>(id ? "jobs/" + id : null)
  const job = status.data?.data
  const active = job?.state === "queued" || job?.state === "running"
  const refresh = status.refresh
  useEffect(() => {
    function restore() {
      const saved = localStorage.getItem(key)
      if (saved && /^[0-9]+$/.test(saved)) setId(saved)
    }
    restore()
  }, [])
  useEffect(() => {
    if (!active || status.error) return
    const timeout = setTimeout(refresh, 5000)
    return () => clearTimeout(timeout)
  }, [active, job, refresh, status.error])
  return <Panel title="后台历史任务" note="近 7 天 · 图表缺口另由系统自动修复">
    <div className="flex flex-wrap items-center gap-3">
      <select aria-label="历史交易对" className="rounded-md border bg-background p-2" value={asset?.id ?? ""} onChange={event => select(event.target.value)}>
        {instruments.map(item => <option key={item.id} value={item.id}>{item.symbol}</option>)}
      </select>
      <Options label="采样周期" options={["1m", "5m", "15m", "1h"] as const} value={interval} onChange={change} />
      <Button variant="outline" disabled={!asset || active || status.loading || action.busy} onClick={() => action.run(async () => {
        const step = steps[interval] * 60000
        const to = Math.floor(Date.now() / step) * step
        const input = { kind: "bar_backfill", instrument_id: asset.id, interval, to, from: to - 7 * 86400000 }
        const result = await write<{job_id: string}>("jobs", input, "POST", ["history", asset.id, interval, to, id || "first"].join(":"))
        setId(result.job_id)
        localStorage.setItem(key, result.job_id)
      })}><History />补齐历史</Button>
      {active && <Button variant="outline" disabled={action.busy} onClick={() => action.run(async () => {
        await write("jobs/" + id + "/cancel", undefined).finally(refresh)
      })}><Square />取消任务</Button>}
    </div>
    <LoadState source={status} />
    {job && <div className="flex flex-wrap items-center gap-3 text-sm">
      #{id} · {instruments.find(item => item.id === job.instrument_id)?.symbol ?? job.instrument_id} · {job.interval} · {job.state}
      <progress aria-label="任务进度" value={job.next_at - job.from} max={job.to - job.from} />缺口 {job.missing_bars} 根
      {job.error_code} {job.retry_at && "重试时间 " + stamp(job.retry_at)}
    </div>}
    <span role="status">{action.notice}</span>
  </Panel>
}
