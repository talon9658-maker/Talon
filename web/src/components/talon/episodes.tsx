import { useState } from "react"
import Link from "next/link"
import { useApi } from "@/hooks/use-api"
import { anomalyName } from "@/lib/anomaly"
import { stamp, type Page } from "@/lib/talon"
import { Panel, LoadState } from "./desk"
import { FilterSelect } from "./filters"

interface Episode {
  id: string
  ticker: string
  start_at: number
  members: {id: string, phase: string, kind: string}[]
}
interface Window {
  minutes: number
  state: string
  matches: number
  articles: { title: string, revision_id: string }[]
}
const kinds: Record<string, string> = { 全部: "", 新闻: "news", 异动: "anomaly", 日历: "calendar", 信号: "signal" }

export function Episodes() {
  const [kind, setKind] = useState("全部")
  const [selected, select] = useState("")
  const timeline = useApi<Page<{ id: string, kind: string, label: string, available_at: number }>>("episodes?limit=30&kind=" + kinds[kind], 60000)
  const list = useApi<Page<Episode>>("anomaly-episodes", 60000)
  const rows = list.data?.data ?? []
  const current = rows.find(item => item.id === selected) ?? rows[0]
  const path = current ? "anomaly-episodes/" + current.id : null
  const detail = useApi<{data: Episode}>(path, 60000)
  const news = useApi<Page<Window>>(path && path + "/news", 60000)
  return <div className="grid min-w-0 gap-4 lg:grid-cols-2">
    <Panel title="聚合异动" action={current && <FilterSelect label="异动事件" value={current.id + " · " + current.ticker}
      options={rows.map(row => row.id + " · " + row.ticker)} onChange={value => select(value.split(" ")[0])} />}>
      <LoadState source={list} empty={!current && "暂无聚合事件"} />
      <LoadState source={detail} />
      {detail.data && <div className="flex flex-wrap gap-3 text-sm">{stamp(detail.data.data.start_at)}
        {detail.data.data.members.filter(m => m.phase === "triggered").map(m => <Link key={m.id} className="underline" href={"/radar?anomaly=" + m.id + "#anomalies"}>{anomalyName(m.kind)}</Link>)}
      </div>}
      <LoadState source={news} />
      {news.data?.data.map(item => <details key={item.minutes} className="text-sm">
        <summary className="cursor-pointer">触发前 {item.minutes} 分钟 · {item.matches} 篇 · {item.state === "coverage_insufficient" ? "新闻覆盖不足" : item.matches ? "已匹配" : "未匹配到相关新闻"}</summary>
        {item.articles?.map(a => <p key={a.revision_id} className="py-2">{a.title}</p>)}
      </details>)}
    </Panel>
    <Panel title="24 小时时间线" action={<FilterSelect label="事件类型" options={Object.keys(kinds)} value={kind} onChange={setKind} />}>
      <LoadState source={timeline} empty={!timeline.data?.data.length && "暂无事件"} />
      <div className="max-h-64 divide-y overflow-auto text-sm">
        {timeline.data?.data.map(item => <div key={item.kind + item.id} className="py-2 wrap-anywhere">
          <time className="block text-xs text-muted-foreground">{stamp(item.available_at)}</time>{item.label}
        </div>)}
      </div>
    </Panel>
  </div>
}
