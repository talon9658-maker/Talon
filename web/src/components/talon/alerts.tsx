"use client"

import Link from "next/link"
import { useState } from "react"
import { BellOff, Check, CircleCheck, EyeOff } from "lucide-react"
import { Button } from "@/components/ui/button"
import { useWorkspace } from "@/hooks/use-workspace"
import { useAction } from "@/hooks/use-api"
import { alertStatus, alertTime, type AlertItem, type AlertAction } from "@/hooks/use-alerts"
import { stamp } from "@/lib/talon"
import { anomalyName, anomalyReading, anomalyState } from "@/lib/anomaly"
import { AlertHistory, NotificationChannels } from "./alert-tools"
import { Heading, LoadState, Metrics, Panel, Status } from "./desk"

function AlertRow({ item }: Readonly<{ item: AlertItem }>) {
  const { changeAlert } = useWorkspace()
  const action = useAction()
  const status = alertStatus(item)
  const strategy = "signal_id" in item
  const [open, setOpen] = useState(false)
  const run = (name: AlertAction) => action.run(() => changeAlert(item, name))
  return <article className="flex flex-wrap items-center gap-3 py-4">
    <Status tone={item.severity === "P1" ? "negative" : "warning"}>{item.severity}</Status>
    <div className="min-w-40 flex-1 space-y-1 wrap-anywhere">
      <Link className="font-medium hover:underline" href={strategy ? "/research?signal=" + item.signal_id : "/radar?anomaly=" + item.trigger_event_id + "#anomalies"}>
        {item.symbol} · {strategy ? item.name + " v" + item.version : anomalyName(item.kind) + " · " + anomalyReading(item)}
      </Link>
      <p className="text-xs text-muted-foreground">{stamp(alertTime(item))} · {anomalyState(item.condition_state)} · {status}</p>
      {strategy && item.muted_until && <p className="text-xs">静默截止 {stamp(item.muted_until)}</p>}
      <span role="status">{action.notice}</span>
    </div>
    <div className="flex flex-wrap gap-1">
      {strategy && <Button size="xs" variant="outline" aria-expanded={open} onClick={() => setOpen(!open)}>证据与历史</Button>}
      {status === "待确认" && <Button size="xs" variant="outline" disabled={action.busy} onClick={() => run("ack")}><Check />确认</Button>}
      {strategy && !item.resolved_at && !item.ignored_at && <>
        <Button size="xs" variant="ghost" disabled={action.busy} onClick={() => run("mute")}><BellOff />静默 1h</Button>
        <Button size="xs" variant="ghost" disabled={action.busy} onClick={() => run("ignore")}><EyeOff />忽略</Button>
        <Button size="xs" variant="ghost" disabled={action.busy} onClick={() => run("resolve")}><CircleCheck />解决</Button>
      </>}
    </div>
    {strategy && open && <AlertHistory key={item.revision} id={item.id} />}
  </article>
}

export function AlertList({ pendingOnly }: Readonly<{ pendingOnly?: boolean }>) {
  const { pending, rows, strategies, anomalies } = useWorkspace()
  const items = pendingOnly ? pending : rows
  const [limit, setLimit] = useState(30)
  return <div className="divide-y">
    <LoadState source={strategies} />
    <LoadState source={anomalies} />
    {items.slice(0, limit).map((item) => <AlertRow key={("signal_id" in item ? "rule" : "event") + item.id} item={item} />)}
    {items.length > limit && <Button variant="outline" onClick={() => setLimit(limit + 30)}>更早记录</Button>}
    {strategies.data && anomalies.data && !items.length && <p className="text-muted-foreground">暂无{pendingOnly && "待确认"}提醒</p>}
  </div>
}

export function Alerts() {
  const { pending, rows, strategies, anomalies } = useWorkspace()
  const loaded = strategies.data && anomalies.data
  return <>
    <Heading title="告警中心" note="策略与异动提醒" />
    <Metrics items={[
      ["待确认", loaded ? pending.length : "—"], ["高优先级", loaded ? pending.filter((item) => item.severity === "P1").length : "—"],
      ["已恢复", loaded ? rows.filter((item) => item.condition_state === "recovered").length : "—"], ["策略提醒", strategies.data?.length ?? "—"],
    ]} />
    <Panel title="提醒记录"><AlertList /></Panel>
    <NotificationChannels />
  </>
}
