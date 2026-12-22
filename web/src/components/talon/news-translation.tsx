"use client"

import { useState } from "react"
import { ExternalLink } from "lucide-react"
import { DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { useApi } from "@/hooks/use-api"
import { stamp, write } from "@/lib/talon"
import { Evidence, LoadState } from "./desk"
import { Options } from "./filters"

export interface NewsArticle {
  title: string
  title_zh?: string
  url: string
  revision_id: string
  published_at: number
  source: string
}
interface Translation {
  title: string
  summary: string
  paragraphs: string[]
  key_facts: string[]
  direction: string
  importance: number
  reason: string
  original: string
  title_only: boolean
  content_status: string
  model: string
  translated_at: number
}

async function loadTranslation(key: string) {
  const [path, query] = key.split("?")
  return write<Translation>(path, { revision_id: new URLSearchParams(query).get("revision_id") })
}
const directions: Record<string, string> = {
  positive: "利多",
  negative: "利空",
  neutral: "中性",
  unknown: "待判断"
}

export function NewsTranslation({
  eventId,
  articles
}: {
  eventId: string
  articles: NewsArticle[]
}) {
  const [revision, setRevision] = useState("")
  const [view, setView] = useState("中文译文")
  const article = articles.find((item) => item.revision_id === revision) ?? articles[0]
  const translated = useApi(
    article
      ? "news-events/" +
          eventId +
          "/translation?revision_id=" +
          encodeURIComponent(article.revision_id)
      : null,
    0,
    loadTranslation
  )
  const detail = translated.data
  return (
    <>
      <DialogHeader>
        <DialogTitle className="pr-6 leading-6">
          {detail?.title ?? article?.title ?? "新闻详情"}
        </DialogTitle>
        <DialogDescription>
          {article?.source} · {stamp(article?.published_at)}
        </DialogDescription>
      </DialogHeader>
      {articles.length > 1 && (
        <label className="grid gap-1 text-xs text-muted-foreground">
          选择事件原文
          <select
            aria-label="选择事件原文"
            value={article?.revision_id ?? ""}
            onChange={(event) => setRevision(event.target.value)}
            className="h-9 w-full min-w-0 rounded-md border bg-background px-2 text-foreground"
          >
            {articles.map((item) => (
              <option key={item.revision_id} value={item.revision_id}>
                {item.source} · {item.title}
              </option>
            ))}
          </select>
        </label>
      )}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Options
          label="新闻阅读语言"
          options={["中文译文", "原文"]}
          value={view}
          onChange={setView}
        />
        {article && (
          <a
            className="inline-flex items-center gap-1 text-xs underline"
            href={/^https?:\/\//i.test(article.url) ? article.url : undefined}
            target="_blank"
            rel="noreferrer"
          >
            来源全文
            <ExternalLink className="size-3" />
          </a>
        )}
      </div>
      {translated.loading && (
        <p role="status" className="text-sm text-muted-foreground">
          正在读取来源正文并生成中文译文…
        </p>
      )}
      {!translated.loading && <LoadState source={translated} />}
      {detail && (
        <>
          <p className="text-xs text-muted-foreground">
            {detail.content_status} · {detail.model} · {stamp(detail.translated_at)}
          </p>
          {view === "中文译文" ? (
            <div className="space-y-5 text-sm leading-7">
              <section>
                <h3 className="mb-1 font-semibold">摘要</h3>
                <p>{detail.summary}</p>
              </section>
              {!!detail.key_facts.length && (
                <section>
                  <h3 className="mb-1 font-semibold">关键事实</h3>
                  <ul className="list-disc space-y-1 pl-5">
                    {detail.key_facts.map((fact, index) => (
                      <li key={index}>{fact}</li>
                    ))}
                  </ul>
                </section>
              )}
              {!!detail.paragraphs.length && (
                <section className="space-y-3">
                  <h3 className="font-semibold">正文译文</h3>
                  {detail.paragraphs.map((paragraph, index) => (
                    <p key={index}>{paragraph}</p>
                  ))}
                </section>
              )}
              {!detail.title_only && (
                <section className="rounded-md border p-3">
                  <h3 className="font-semibold">模型解读</h3>
                  <Evidence
                    items={[
                      ["潜在方向", directions[detail.direction] ?? "待判断"],
                      ["重要性", detail.importance + " / 5"]
                    ]}
                  />
                  <p>{detail.reason}</p>
                </section>
              )}
            </div>
          ) : (
            <section className="space-y-3 text-sm leading-7">
              <h3 className="font-semibold">{article?.title}</h3>
              {detail.original ? (
                detail.original
                  .split(/\n+/)
                  .map((paragraph, index) => <p key={index}>{paragraph}</p>)
              ) : (
                <p>当前仅取得标题，可通过来源全文阅读原始报道。</p>
              )}
            </section>
          )}
        </>
      )}
    </>
  )
}
