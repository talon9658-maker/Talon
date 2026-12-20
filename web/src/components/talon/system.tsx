"use client"

import Link from "next/link"
import { Archive, Pause, Play } from "lucide-react"
import { Button } from "@/components/ui/button"
import { useApi, useAction } from "@/hooks/use-api"
import { write } from "@/lib/talon"
import { Evidence, Heading, LoadState, Metrics, Panel, split } from "./desk"

interface SystemStatus {
  heap_bytes: number
  goroutines: number
  disk: { total_bytes: number, budget_bytes: number, available_bytes: number, protected: boolean, history_paused: boolean }
  research: { paused: boolean, revision: number }
  backup: { state: string, name: string }
  websocket: { subscribed: number, limit: number }
  quote_pipeline: Record<string, { state: string, p99_ms: number | null }>
  queues: { station_pending: number, external_pending: number, tracking_due: number }
}

const states: Record<string, string> = {
  online: "在线", offline: "离线", partial: "部分可用", ready: "已就绪", initializing: "连接中",
  unavailable: "暂不可用", idle: "空闲", running: "进行中", restricted: "访问受限", stale: "已过期",
  disabled: "已停用", failed: "失败", degraded: "部分异常", error: "采集异常", healthy: "全部正常",
}

function storage(bytes: number) {
  return (bytes / 1048576).toFixed(1) + " MiB"
}

export function System() {
  const status = useApi<SystemStatus>("system", 10000)
  const health = useApi<{market: string, ready: boolean, version: string}>("health", 10000)
  const archive = useApi<{space_limited: boolean, tiers: {source_interval_ms: number, target_interval_ms: number, standard_days: number, focused_days: number, sample: unknown}[]}>("system/archive-preview", 60000)
  const action = useAction()
  const data = status.data
  if (!data) return <LoadState source={status} />
  const { disk, research, queues, backup, websocket } = data
  return <>
    <Heading title="系统状态" note="本地服务与数据质量" tag={disk.protected ? "磁盘保护中" : "本机工作区"} />
    <Metrics items={[["堆内存", storage(data.heap_bytes)], ["协程", data.goroutines], ["磁盘占用", storage(disk.total_bytes)],
      ["实时订阅", websocket.subscribed, "/ " + websocket.limit]]} />
    <div className={split}>
      <Panel title="服务概览">
        <LoadState source={health} />
        <Evidence items={[
          ["服务版本", health.data?.version], ["行情状态", health.data && (states[health.data.market] ?? health.data.market)],
          ...Object.entries(data.quote_pipeline).map(([key, value]) => [key === "SPOT" ? "现货" : "永续合约", (states[value.state] ?? value.state) + (value.p99_ms == null ? "" : " · P99 " + value.p99_ms + " ms")] as const),
          ["站内待处理", queues.station_pending], ["外部待发送", queues.external_pending], ["到期追踪", queues.tracking_due],
          ["历史补采", disk.history_paused ? "暂停" : "已开放"], ["可用空间", storage(disk.available_bytes)], ["存储预算", storage(disk.budget_bytes)],
        ]} />
        <a className="text-sm hover:underline" href="/api/v1/resources" download="talon-resources.json">下载资源快照</a>
        <Link href="/data" className="text-sm hover:underline">查看数据来源与缺口</Link>
      </Panel>
      <Panel title="研究与备份">
        <Evidence items={[["研究任务", research.paused ? "已暂停" : "运行中"], ["备份", backup.name || states[backup.state] || backup.state]]} />
        <Button variant="outline" disabled={action.busy} onClick={() => action.run(async () => {
          await write("system/research", { paused: !research.paused, revision: research.revision }, "PUT").finally(status.refresh)
        })}>{research.paused ? <Play /> : <Pause />}{research.paused ? "恢复" : "暂停"}研究任务</Button>
        <Button variant="outline" disabled={action.busy || disk.protected || backup.state === "running"} onClick={() => action.run(async () => {
          await write("system/backups?scope=core", undefined).finally(status.refresh)
        }, "核心备份已创建")}><Archive />创建核心备份</Button>
        <p role="status">{action.notice}</p>
      </Panel>
    </div>
    <Panel title="归档预览" note={archive.data?.space_limited ? "存储空间受限" : "普通 / 重点保留天数"}>
      <LoadState source={archive} />
      {archive.data?.tiers.map(tier => <details key={tier.source_interval_ms}>
        <summary className="cursor-pointer">{tier.source_interval_ms / 60000}m → {tier.target_interval_ms / 60000}m · {tier.standard_days} / {tier.focused_days} 天</summary>
        <pre className="max-h-48 overflow-auto text-xs">{tier.sample ? JSON.stringify(tier.sample, null, 2) : "暂无到期分片"}</pre>
      </details>)}
    </Panel>
  </>
}
