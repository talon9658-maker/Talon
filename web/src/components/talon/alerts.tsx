"use client"

import { Check } from "lucide-react"
import { Button } from "@/components/ui/button"
import { signals } from "@/data/mockData"
import { useWorkspace } from "@/hooks/use-workspace"
import { Heading, Metrics, Panel, Status } from "./desk"

interface AlertListProps {
  readonly pendingOnly?: boolean
}

export function AlertList({ pendingOnly }: AlertListProps) {
  const { pending, acknowledge } = useWorkspace()
  const rows = pendingOnly ? pending : signals
  return (
    <div className="divide-y" aria-live="polite">
      {rows.map((signal) => (
        <article key={signal.id} className="flex items-center gap-3 py-4">
          {!pendingOnly && <Status tone={signal.priority === "P1" ? "negative" : "warning"}>{signal.priority}</Status>}
          <div className="flex-1">
            <h3 className="font-medium">{signal.id.toUpperCase()}USDT · {signal.title}</h3>
            <p className="mt-1 text-xs leading-5 text-muted-foreground">{signal.detail} · {signal.time}</p>
          </div>
          {pending.includes(signal) ? (
            <Button size="sm" variant="outline" onClick={() => acknowledge(signal.id)}><Check />确认</Button>
          ) : <span className="text-xs text-muted-foreground">已确认</span>}
        </article>
      ))}
      {!rows.length && <p className="text-muted-foreground">暂无待确认提醒</p>}
      {!pendingOnly && (
        <article className="flex items-center gap-3 py-4">
          <Status>已恢复</Status>
          <div className="flex-1">
            <h3 className="font-medium">SOLUSDT · 波动率回到观察区间</h3>
            <p className="mt-1 text-xs text-muted-foreground">恢复时间 12:18</p>
          </div>
          <span className="text-xs text-muted-foreground">已归档</span>
        </article>
      )}
    </div>
  )
}

export function Alerts() {
  const { pending } = useWorkspace()
  return (
    <>
      <Heading title="告警中心" note="待确认提醒与历史触发记录" tag="演示队列" />
      <Metrics items={[
        ["待确认", pending.length, "条"], ["高优先级", pending.filter((item) => item.priority === "P1").length, "条"],
        ["已恢复", 1, "条"], ["通知渠道", "站内", "示意"],
      ]} />
      <Panel title="提醒记录" note="触发依据与时间"><AlertList /></Panel>
    </>
  )
}
