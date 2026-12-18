"use client"

import { Suspense, useState } from "react"
import Link from "next/link"
import { useSearchParams } from "next/navigation"
import { Save } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { useAction, useApi } from "@/hooks/use-api"
import { stamp, write, type Page } from "@/lib/talon"
import { Evidence, Heading, LoadState, Panel, split, Status } from "./desk"
import { FilterSelect, Options } from "./filters"

interface Review {
  rule_id: string
  version: number
  name: string
  mode: string
  horizon_ms: number
  sample_group: string
  total: number
  pending: number
  missing: number
  covered: number
  average_return: number | null
  average_excess: number | null
}
interface Signal {
  id: string
  name: string
  instrument_id: string
  symbol: string
  market: string
  version: number
  mode: string
  cutoff_at: number
  evidence: { truth: string }
  delivery: string
}
interface Track {
  horizon_ms: number
  status: string
  return_ratio: string
  excess_return: string
  due_at: number
}
interface Feedback {
  verdict: string
  note: string
  updated_at: number
}

function percent(value: string | number | null) {
  if (value == null || value === "") return "—"
  return (Number(value) * 100).toFixed(2) + "%"
}

export function Research() {
  const [origin, setOrigin] = useState("实时")
  const [group, setGroup] = useState("全部信号")
  const groupQuery = group === "全部信号" ? "" : "&sample_group=" + (group === "机会信号" ? "opportunity" : "risk")
  const review = useApi<Page<Review>>("strategy-review?origin=" + (origin === "实时" ? "live" : "backfill") + groupQuery, 60000)
  return <>
    <Heading title="研究中心" note="按策略版本、运行模式与观察期限复盘" action={
      <Options label="样本来源" options={["实时", "回补"]} value={origin} onChange={setOrigin} />
    } />
    <Panel title="策略复盘" note={stamp(review.data?.as_of)} action={
      <FilterSelect label="样本分类" options={["全部信号", "机会信号", "风险信号"]} value={group} onChange={setGroup} />
    }>
      <LoadState source={review} empty={!review.data?.data.length && "暂无复盘样本"} />
      <Table>
        <TableHeader><TableRow>
          <TableHead>策略</TableHead><TableHead>期限</TableHead><TableHead>覆盖 / 总数</TableHead>
          <TableHead>未到期</TableHead><TableHead>缺失</TableHead><TableHead>平均变化</TableHead><TableHead>平均超额</TableHead>
        </TableRow></TableHeader>
        <TableBody>{review.data?.data.map((row) => <TableRow key={[row.rule_id, row.version, row.mode, row.sample_group, row.horizon_ms].join(":")}>
          <TableCell>{row.name} v{row.version} · {row.mode}</TableCell><TableCell>{row.horizon_ms / 3600000}h</TableCell>
          <TableCell>{row.covered} / {row.total}</TableCell><TableCell>{row.pending}</TableCell><TableCell>{row.missing}</TableCell>
          <TableCell>{percent(row.average_return)}</TableCell><TableCell>{percent(row.average_excess)}</TableCell>
        </TableRow>)}</TableBody>
      </Table>
    </Panel>
    {origin === "实时" && <Suspense><SignalHistory refresh={review.refresh} /></Suspense>}
  </>
}

function SignalHistory({ refresh }: Readonly<{ refresh: () => void }>) {
  const [cursor, setCursor] = useState("")
  const signals = useApi<Page<Signal>>("strategy-signals?limit=30&cursor=" + cursor, 30000)
  const id = useSearchParams().get("signal") ?? signals.data?.data[0]?.id
  const path = id && /^\d+$/.test(id) ? "strategy-signals/" + id : null
  const detail = useApi<{ data: Signal }>(path, 30000)
  const item = detail.data?.data
  const tracks = useApi<Page<Track>>(path && path + "/tracks", 30000)
  const feedback = useApi<Feedback>(path && path + "/feedback")
  return <div className={split}>
    <Panel title="实时信号追踪">
      <LoadState source={signals} empty={!signals.data?.data.length && "暂无信号"} />
      <div className="max-h-96 divide-y overflow-auto">
        {signals.data?.data.map((row) => <Link key={row.id} href={"/research?signal=" + row.id} scroll={false}
          aria-current={id === row.id} className="flex flex-wrap justify-between gap-2 p-3 hover:bg-muted aria-current:bg-muted">
          <strong>{row.symbol} · {row.name} v{row.version}</strong><time>{stamp(row.cutoff_at)}</time>
        </Link>)}
      </div>
      <div className="flex gap-2">
        {cursor && <Button variant="outline" size="xs" onClick={() => setCursor("")}>最新</Button>}
        {signals.data?.next_cursor && <Button variant="outline" size="xs" onClick={() => setCursor(signals.data?.next_cursor ?? "")}>更早记录</Button>}
      </div>
    </Panel>
    <Panel title="信号详情" note={item && item.name + " v" + item.version}>
      <LoadState source={detail} empty={!path && "暂无选中信号"} />
      {item && <>
        {item.market === "SPOT" ? <Link className="underline" href={"/assets?instrument=" + item.instrument_id}>{item.symbol}</Link> : item.symbol}
        <Evidence items={[["触发时间", stamp(item.cutoff_at)], ["模式", item.mode], ["投递", item.delivery]]} />
        <details><summary className="cursor-pointer">触发证据 · {item.evidence.truth}</summary>
          <pre className="max-h-60 overflow-auto text-xs">{JSON.stringify(item.evidence, null, 2)}</pre>
        </details>
        <LoadState source={tracks} empty={!tracks.data?.data.length && "暂无追踪数据"} />
        {tracks.data?.data.map((track) => <div key={track.horizon_ms} className="space-y-1 border-t pt-3">
          <strong>{track.horizon_ms / 3600000}h · {stamp(track.due_at)}</strong> <Status>{track.status}</Status>
          <p>区间 {percent(track.return_ratio)} · 超额 {percent(track.excess_return)}</p>
        </div>)}
        <LoadState source={feedback} />
        <SignalDetails key={item.id} id={item.id} tracks={tracks.data?.data ?? []} refresh={refresh} />
        {feedback.data && <FeedbackForm key={item.id} id={item.id} value={feedback.data} refresh={() => { feedback.refresh(); refresh() }} />}
      </>}
    </Panel>
  </div>
}

function SignalDetails({id, tracks, refresh}: Readonly<{id: string, tracks: Track[], refresh: () => void}>) {
  const path = "strategy-signals/" + id
  const deliveries = useApi<Page<{channel: string, severity: string, status: string, attempts: number}>>(path + "/deliveries", 30000)
  const history = useApi<Page<{id: string, data_as_of: number, result: Track}>>(path + "/track-backfills")
  const action = useAction()
  return <>
    <h3>外部投递</h3>
    <LoadState source={deliveries} empty={!deliveries.data?.data.length && "暂无外部投递"} />
    {deliveries.data?.data.map(row => <p key={row.channel + row.severity}>{row.channel} · {row.severity} · {row.status} · {row.attempts} 次</p>)}
    <h3>历史补算</h3>
    <div className="flex flex-wrap gap-2">
      {tracks.map(track => <Button key={track.horizon_ms} size="xs" variant="outline" disabled={action.busy}
        onClick={() => action.run(async () => {
          await write(path + "/track-backfills", { horizon_ms: track.horizon_ms, as_of: Date.now() })
          history.refresh()
          refresh()
        }, "已完成补算")}>补算 {track.horizon_ms / 3600000}h</Button>)}
    </div>
    <span role="status">{action.notice}</span>
    <LoadState source={history} empty={!history.data?.data.length && "暂无补算记录"} />
    {history.data?.data.map(row => <p key={row.id}>{stamp(row.data_as_of)} · {row.result.horizon_ms / 3600000}h · {row.result.status} · {percent(row.result.return_ratio)}</p>)}
  </>
}

const verdicts = { 未复核: "unreviewed", 有效: "useful", 误报: "false_positive" }
function FeedbackForm({ id, value, refresh }: Readonly<{ id: string, value: Feedback, refresh: () => void }>) {
  const action = useAction()
  const [note, setNote] = useState(value.note)
  const labels = Object.keys(verdicts) as (keyof typeof verdicts)[]
  const [label, setLabel] = useState(labels.find((key) => verdicts[key] === value.verdict) ?? "未复核")
  return <fieldset disabled={action.busy} className="grid gap-3">
    <Options label="复核结果" options={labels} value={label} onChange={setLabel} />
    <Textarea value={note} aria-label="复盘备注" onChange={(event) => setNote(event.target.value)} />
    <Button variant="outline" onClick={() => action.run(async () => {
      await write("strategy-signals/" + id + "/feedback", { verdict: verdicts[label], note }, "PUT")
      refresh()
    }, "已保存反馈")}><Save />保存反馈</Button>
    <span role="status">{action.notice || stamp(value.updated_at)}</span>
  </fieldset>
}
