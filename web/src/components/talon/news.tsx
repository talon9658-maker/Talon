"use client"

import { useState } from "react"
import { ExternalLink } from "lucide-react"
import { useMarket } from "@/hooks/use-workspace"
import { useApi } from "@/hooks/use-api"
import { stamp, type Page } from "@/lib/talon"
import { Evidence, Heading, LoadState, Panel, split } from "./desk"
import { Options } from "./filters"
import { NewsTools, ReviewNews } from "./news-tools"

interface EventItem {
  id: string
  category: string
  articles: { title: string, url: string, revision_id: string, published_at: number, source: string }[]
  assessment: { credibility: number, importance: number | null, direction: string, reason: string }
}

export function News() {
  const { watched } = useMarket()
  const [category, setCategory] = useState("全部")
  const [ticker, setTicker] = useState("")
  const [selected, setSelected] = useState("")
  const asset = watched.find((item) => item.ticker === ticker) ?? watched[0]
  const path = category === "关注资产" ? asset && "news-events?asset_id=" + asset.asset_id
    : category === "宏观" ? "news-events?category=macro" : "news-events"
  const feed = useApi<Page<EventItem> & { truncated: boolean }>(path ?? null, 60000)
  const items = feed.data?.data ?? []
  const event = items.find((item) => item.id === selected) ?? items[0]
  const matches = useApi<Page<unknown> & { window_minutes: number }>(event ? "news-events/" + event.id + "/anomalies" : null, 60000)
  return <>
    <Heading title="新闻中心" note="资产新闻与宏观动态" tag={stamp(feed.data?.as_of)} />
    <div className="flex flex-wrap justify-between gap-2">
      <Options label="新闻分类" options={["全部", "关注资产", "宏观"]} value={category} onChange={setCategory} />
      {category === "关注资产" && asset && <Options label="关注资产" options={watched.map((item) => item.ticker)} value={asset.ticker} onChange={setTicker} />}
    </div>
    <div className={split}>
      <Panel title="最新事件" note={feed.data?.truncated ? "仅展示部分匹配结果" : undefined}>
        <LoadState source={feed} empty={!items.length && (path ? "暂无相关新闻" : "尚未关注资产")} />
        <div className="max-h-[60vh] divide-y overflow-auto">
          {items.map((item) => <button type="button" key={item.id} aria-pressed={event === item} onClick={() => setSelected(item.id)}
            className="block w-full space-y-2 p-3 text-left wrap-anywhere hover:bg-muted/60 aria-pressed:bg-muted">
            <strong className="block font-medium">{item.articles[0]?.title}</strong>
            <span className="text-xs text-muted-foreground">{item.articles[0]?.source} · {stamp(item.articles[0]?.published_at)}</span>
          </button>)}
        </div>
      </Panel>
      {event && <Panel title="事件详情" note={event.category}>
        {event.articles.map((article) => <a key={article.revision_id} className="wrap-anywhere hover:underline"
          href={/^https?:\/\//i.test(article.url) ? article.url : undefined} target="_blank" rel="noreferrer">
          {article.title} <ExternalLink className="inline size-3" />
        </a>)}
        <Evidence items={[["可信度", event.assessment.credibility], ["重要性", event.assessment.importance ?? "—"],
          ["方向", event.assessment.direction], ["关联异动", matches.data ? matches.data.data.length + " 条 / " + matches.data.window_minutes + " 分钟" : "—"]]} />
        <LoadState source={matches} />
        <p className="text-sm text-muted-foreground">{event.assessment.reason}</p>
        <ReviewNews key={event.id} id={event.id} articles={items.flatMap(item => item.articles)} refresh={feed.refresh} />
      </Panel>}
    </div>
    <NewsTools refresh={feed.refresh} />
  </>
}
