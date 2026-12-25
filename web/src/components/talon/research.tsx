"use client"

import { Suspense, useState } from "react"
import Link from "next/link"
import { useRouter, useSearchParams } from "next/navigation"
import { Save } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { useAction, useApi } from "@/hooks/use-api"
import { stamp, write, type Page } from "@/lib/talon"
import { Evidence, Heading, LoadState, Panel, split, Status } from "./desk"
import { FilterSelect, Options, useCursorPage, useListPage } from "./filters"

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

const runModes: Record<string, string> = { observation: "观察", strict: "正式" }

function percent(value: string | number | null) {
  if (value == null || value === "") return "—"
  return (Number(value) * 100).toFixed(2) + "%"
}

function horizon(milliseconds: number) {
  const minutes = Math.round(milliseconds / 60_000)
  if (minutes < 60) return minutes + " 分钟"
  const hours = minutes / 60
  if (hours % 24 === 0) return hours / 24 + " 天"
  if (Number.isInteger(hours)) return hours + " 小时"
  return Math.floor(hours) + " 小时 " + minutes % 60 + " 分钟"
}

export function Research() {
  const [origin, setOrigin] = useState<"实时追踪" | "历史补算">("实时追踪")
  const [group, setGroup] = useState("全部信号")
  const live = origin === "实时追踪"
  const groupQuery = group === "全部信号" ? "" : "&sample_group=" + (group === "机会信号" ? "opportunity" : "risk")
  const review = useApi<Page<Review>>("strategy-review?origin=" + (live ? "live" : "backfill") + groupQuery, 60000)
  const page = useListPage("预警复盘", review.data?.data, origin + group)
  return <>
    <Heading title="研究中心" note="复盘预警规则命中后不同期限的价格变化，核对样本覆盖。" />
    <Panel title="预警复盘" note={live ? "按规则版本与运行模式汇总实时追踪结果。" : "汇总已补算的追踪结果。"} action={
      <div className="flex flex-wrap items-center gap-2">
        <Options label="复盘结果来源" options={["实时追踪", "历史补算"]} value={origin} onChange={setOrigin} />
        <FilterSelect label="样本分类" options={["全部信号", "机会信号", "风险信号"]} value={group} onChange={setGroup} />
      </div>
    }>
      <LoadState source={review} empty={!review.data?.data.length && "暂无复盘样本"} />
      <Table>
        <TableHeader><TableRow>
          <TableHead>预警规则</TableHead><TableHead>追踪期限</TableHead><TableHead>完整 / 总样本</TableHead>
          <TableHead>未到期</TableHead><TableHead>缺失</TableHead><TableHead>平均价格变化</TableHead><TableHead>相对 BTC 平均超额</TableHead>
        </TableRow></TableHeader>
        <TableBody>{page.rows.map((row) => <TableRow key={[row.rule_id, row.version, row.mode, row.sample_group, row.horizon_ms].join(":")}>
          <TableCell>{row.name} v{row.version} · {runModes[row.mode] ?? row.mode}</TableCell><TableCell>{horizon(row.horizon_ms)}</TableCell>
          <TableCell>{row.covered} / {row.total}</TableCell><TableCell>{row.pending}</TableCell><TableCell>{row.missing}</TableCell>
          <TableCell>{percent(row.average_return)}</TableCell><TableCell>{percent(row.average_excess)}</TableCell>
        </TableRow>)}</TableBody>
      </Table>
      {page.controls}
    </Panel>
    {live && <Suspense><SignalHistory refresh={review.refresh} /></Suspense>}
  </>
}

function SignalHistory({ refresh }: Readonly<{ refresh: () => void }>) {
  const router = useRouter()
  const selected = useSearchParams().get("signal")
  const signals = useCursorPage<Signal>("实时信号追踪", "strategy-signals", 30000, () => {
    if (selected) router.replace("/research", { scroll: false })
  })
  const id = selected ?? signals.data?.data[0]?.id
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
      {signals.controls}
    </Panel>
    <Panel title="信号详情" note={item && item.name + " v" + item.version}>
      <LoadState source={detail} empty={!path && "暂无选中信号"} />
      {item && <>
        {item.market === "SPOT" ? <Link className="underline" href={"/assets?instrument=" + item.instrument_id}>{item.symbol}</Link> : item.symbol}
        <Evidence items={[["命中时间", stamp(item.cutoff_at)], ["运行模式", runModes[item.mode] ?? item.mode], ["投递", item.delivery]]} />
        <details><summary className="cursor-pointer">触发证据 · {item.evidence.truth}</summary>
          <pre className="max-h-60 overflow-auto text-xs">{JSON.stringify(item.evidence, null, 2)}</pre>
        </details>
        <LoadState source={tracks} empty={!tracks.data?.data.length && "暂无追踪数据"} />
        {tracks.data?.data.map((track) => <div key={track.horizon_ms} className="space-y-1 border-t pt-3">
          <strong>{horizon(track.horizon_ms)} · {stamp(track.due_at)}</strong> <Status>{track.status}</Status>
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
  const history = useCursorPage<{id: string, data_as_of: number, result: Track}>("历史补算", path + "/track-backfills")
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
        }, "已完成补算")}>补算 {horizon(track.horizon_ms)}</Button>)}
    </div>
    <span role="status">{action.notice}</span>
    <LoadState source={history} empty={!history.data?.data.length && "暂无补算记录"} />
    {history.data?.data.map(row => <p key={row.id}>{stamp(row.data_as_of)} · {horizon(row.result.horizon_ms)} · {row.result.status} · {percent(row.result.return_ratio)}</p>)}
    {history.controls}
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
