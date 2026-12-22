"use client"

import { Options, useListPage } from "./filters"
import { useMarket } from "@/hooks/use-workspace"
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

function AlertRow({ item, busy }: Readonly<{ item: AlertItem, busy: boolean }>) {
  const asset = useMarket().instruments.find(entry => entry.symbol === item.symbol)
  const { changeAlert } = useWorkspace()
  const action = useAction()
  const status = alertStatus(item)
  const strategy = "signal_id" in item
  const [open, setOpen] = useState(false)
  const run = (name: AlertAction) => action.run(() => changeAlert(item, name))
  return <article className="flex flex-wrap items-center gap-3 py-4">
    <Status tone={item.severity === "P1" ? "negative" : "warning"}>{item.severity}</Status>
    <div className="min-w-40 flex-1 space-y-1 wrap-anywhere">
      {strategy ? <Link className="font-medium hover:underline" href={"/research?signal=" + item.signal_id}>
        {item.symbol} · {item.name} v{item.version}
      </Link> : <button type="button" className="text-left font-medium hover:underline" aria-expanded={open} onClick={() => setOpen(value => !value)}>
        {item.symbol} · {anomalyName(item.kind)} · {anomalyReading(item)}
      </button>}
      <p className="text-xs text-muted-foreground">{stamp(alertTime(item))} · {anomalyState(item.condition_state)} · {status}</p>
      {strategy && item.muted_until && <p className="text-xs">静默截止 {stamp(item.muted_until)}</p>}
      <span role="status">{action.notice}</span>
    </div>
    {!strategy && open && <div className="w-full rounded-md bg-muted/40 px-3 py-2 text-xs text-muted-foreground">
      <p>触发值 {item.value} · 阈值 {item.threshold} · {anomalyState(item.condition_state)}</p>
      <p>事件编号 {item.trigger_event_id} · 查看 K 线可回看触发时点</p>
    </div>}
    <div className="flex flex-wrap gap-1">
      {strategy && <Button size="xs" variant="outline" aria-expanded={open} onClick={() => setOpen(!open)}>证据与历史</Button>}
      {asset && <Link className="self-center px-2 text-xs underline" href={"/assets?instrument=" + asset.id + "&at=" + alertTime(item)}>查看 K 线</Link>}
      {status === "待确认" && <Button size="xs" variant="outline" disabled={busy || action.busy} onClick={() => run("ack")}><Check />确认</Button>}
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
  const { pending, rows, strategies, anomalies, acknowledgeRecovered } = useWorkspace()
  const [filter, setFilter] = useState("全部")
  const [severity, setSeverity] = useState("全部级别")
  const [mode, setMode] = useState("按时间")
  const batch = useAction()
  const items = (pendingOnly ? pending : rows).filter(item =>
    (severity === "全部级别" || item.severity === severity) &&
    (filter === "全部" || (filter === "已恢复" ? item.condition_state === "recovered" : alertStatus(item) === filter)))
  const recovered = items.filter(item => item.condition_state === "recovered" && alertStatus(item) === "待确认")
  const grouped = mode === "合并同类"
  const groups = new Map<string, AlertItem[]>()
  for (const item of items) {
    const type = "signal_id" in item ? item.name + " v" + item.version : anomalyName(item.kind)
    const key = grouped ? item.symbol + " · " + type : ("signal_id" in item ? "rule" : "event") + item.id
    const group = groups.get(key)
    if (group) group.push(item)
    else groups.set(key, [item])
  }
  const page = useListPage(pendingOnly ? "待确认提醒" : "提醒记录", Array.from(groups), [filter, severity, mode].join())
  function confirmBatch() {
    if (!window.confirm("确认筛选结果中已恢复的 " + recovered.length + " 条提醒？包含其他分页。")) return
    void batch.run(async () => {
      const failed = await acknowledgeRecovered(recovered)
      batch.setNotice("已确认 " + (recovered.length - failed) + " 条" + (failed ? "，失败 " + failed + " 条，可重试" : ""))
    })
  }
  return <div className="divide-y">
    {!pendingOnly && <div className="flex flex-wrap items-center gap-2 pb-3">
      <Options label="提醒状态" options={["全部", "待确认", "已恢复", "已确认"]} value={filter} onChange={setFilter} />
      <Options label="优先级" options={["全部级别", "P1", "P2"]} value={severity} onChange={setSeverity} />
      <Options label="分组" options={["按时间", "合并同类"]} value={mode} onChange={setMode} />
      <Button size="sm" variant="outline" disabled={batch.busy || !recovered.length || !strategies.data || !anomalies.data} onClick={confirmBatch}>
        <Check />{batch.busy ? "确认中…" : "确认已恢复项（" + recovered.length + "）"}
      </Button>
      <span role="status" className="text-xs">{batch.notice}</span>
    </div>}
    <LoadState source={strategies} />
    <LoadState source={anomalies} />
    {page.rows.map(([key, group]) => group.length === 1 ? <AlertRow key={key} item={group[0]} busy={batch.busy} /> :
      <details key={key} className="py-3"><summary className="cursor-pointer">{key} · {group.length} 条 · 待确认 {group.filter(item => alertStatus(item) === "待确认").length}</summary>
        {group.map(item => <AlertRow key={item.id} item={item} busy={batch.busy} />)}
      </details>)}
    {page.controls}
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
