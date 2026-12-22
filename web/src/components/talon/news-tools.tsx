import { useState } from "react"
import { Save } from "lucide-react"
import { Input } from "@/components/ui/input"
import { Button } from "@/components/ui/button"
import { useAction, useApi } from "@/hooks/use-api"
import { stamp, write, type Page } from "@/lib/talon"
import { LoadState, Panel, split } from "./desk"
import { Options, useListPage } from "./filters"

export function Category({ value }: Readonly<{ value?: string }>) {
  return <select name="category" aria-label="分类" className="rounded-md border bg-background p-2" defaultValue={value}>
    <option value="macro">宏观</option><option value="regulation">监管</option><option value="world">国际</option>
    <option value="exchange">交易所</option><option value="security">安全</option><option value="project">项目</option>
  </select>
}

interface Review {
  revision_id: string
  direction_review?: {id: string, direction: string, note: string}
  corroboration?: {id: string, verdict: string, note: string, compared_title: string}
}
interface ReviewProps {
  id: string
  articles: {title: string, revision_id: string}[]
  refresh: () => void
}

export function ReviewNews({id, articles, refresh}: Readonly<ReviewProps>) {
  const path = "news-events/" + id
  const detail = useApi<{data: Review}>(path)
  const [mode, setMode] = useState("方向核验")
  const action = useAction()
  const row = detail.data?.data
  if (!row) return <LoadState source={detail} />
  const compare = mode === "来源印证"
  const prior = compare ? row.corroboration : row.direction_review
  const options = articles.filter(item => item.revision_id !== row.revision_id)
  return <>
    <Options label="核验方式" options={["方向核验", "来源印证"]} value={mode} onChange={setMode} />
    {prior && <p className="text-xs wrap-anywhere">{compare ? row.corroboration?.verdict : row.direction_review?.direction} · {prior.note}</p>}
    <form key={mode} className="grid min-w-0 gap-2 text-sm" onSubmit={event => {
      event.preventDefault()
      const form = event.currentTarget
      const body = { ...Object.fromEntries(new FormData(form)), revision_id: row.revision_id, review_id: prior?.id ?? "" }
      void action.run(async () => {
        await write(path + (compare ? "/corroboration" : "/direction-review"), body).finally(detail.refresh)
        form.reset()
        refresh()
      }, "已保存核验")
    }}>
      {compare && <select required aria-label="对照报道" name="compared_revision_id" className="min-w-0 rounded-md border bg-background p-2">
        <option value="">选择对照报道</option>
        {options.map(a => <option key={a.revision_id} value={a.revision_id}>{a.title}</option>)}
      </select>}
      <select name={compare ? "verdict" : "direction"} aria-label="核验结论" className="rounded-md border bg-background p-2">
        <option value="unknown">待定</option>
        {compare ? <><option value="independent">独立来源</option><option value="syndicated">转载</option><option value="conflict">冲突</option></>
          : <><option value="positive">利多</option><option value="negative">利空</option><option value="neutral">中性</option></>}
      </select>
      <Input name="note" aria-label="核验依据" placeholder="核验依据" required maxLength={120} />
      <Button type="submit" variant="outline" disabled={action.busy}><Save />保存核验</Button>
    </form>
    <span role="status">{action.notice}</span>
  </>
}

interface Heat { ticker: string, asset_id: string, percentile: number | null, current: { events: number, total: number | null, status: string } }
const heatStatus: Record<string, string> = {
  ready: "已就绪", coverage_insufficient: "新闻来源覆盖不足", publication_unknown: "发布时间待确认",
  scan_limit: "达到扫描上限", warmup: "历史样本积累中", no_watch: "暂无自选资产",
}
export function NewsTools({ refresh }: Readonly<{refresh: () => void}>) {
  const sources = useApi<Page<{name: string, status: string, success_at: number}>>("news-sources", 60000)
  const alerts = useApi<Page<{event_id: string, title: string, emitted_at: number}>>("news-alerts", 60000)
  const ranking = useApi<Page<Heat>>("news-heat/ranking", 60000)
  const [selected, select] = useState("")
  const rows = ranking.data?.data ?? []
  const alertsPage = useListPage("新闻提醒", alerts.data?.data)
  const sourcePage = useListPage("新闻来源", sources.data?.data)
  const active = rows.find(row => row.asset_id === selected) ?? rows[0]
  const heat = useApi<{status: string, baseline_samples: number, minimum_samples: number}>(active ? "news-heat?asset_id=" + active.asset_id : null, 60000)
  const action = useAction()
  return <div className={split}>
    <Panel title="自选新闻热度" note="24 小时">
      <LoadState source={ranking} empty={!active && "暂无关注资产"} />
      {rows.map(row => <Button key={row.asset_id} variant={row === active ? "secondary" : "ghost"} className="justify-between" onClick={() => select(row.asset_id)}>
        {row.ticker}<span>{row.current.total == null ? heatStatus[row.current.status] ?? "状态未知" : row.current.events + " 条 · " + (row.percentile == null ? "样本积累中" : "分位 " + row.percentile.toFixed(2))}</span>
      </Button>)}
      <LoadState source={heat} />
      {heat.data && <p>{active?.ticker} · 基线样本 {heat.data.baseline_samples} / {heat.data.minimum_samples} · {heatStatus[heat.data.status] ?? "状态未知"}</p>}
      <h3>新闻提醒</h3><LoadState source={alerts} empty={!alerts.data?.data.length && "暂无新闻提醒"} />
      {alertsPage.rows.map(a => <p key={a.event_id} className="wrap-anywhere">{stamp(a.emitted_at)} · {a.title}</p>)}
      {alertsPage.controls}
    </Panel>
    <Panel title="新闻来源">
      <LoadState source={sources} />
      {sourcePage.rows.map(source => <p className="text-sm" key={source.name}>{source.name} · {source.status}<br />{stamp(source.success_at)}</p>)}
      {sourcePage.controls}
      <details><summary className="cursor-pointer">手动录入</summary>
        <form className="mt-3 grid gap-2" onSubmit={event => {
          event.preventDefault()
          const form = event.currentTarget
          const fields = Object.fromEntries(new FormData(form))
          void action.run(async () => {
            const published_at = fields.published_at ? Date.parse(String(fields.published_at) + "+08:00") : 0
            await write("news-events/manual", { ...fields, published_at })
            form.reset()
            refresh()
          }, "新闻已录入")
        }}>
          <Input required name="title" placeholder="新闻标题" aria-label="新闻标题" />
          <Input required type="url" name="url" placeholder="https://" aria-label="原文链接" />
          <Category /><label>发布时间（北京时间）<Input name="published_at" type="datetime-local" /></label>
          <Button type="submit" disabled={action.busy}><Save />录入</Button><span role="status">{action.notice}</span>
        </form>
      </details>
    </Panel>
  </div>
}
