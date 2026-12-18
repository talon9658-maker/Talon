"use client"

import { useState } from "react"
import { Card } from "@/components/ui/card"
import { news } from "@/data/mockData"
import { useMarket } from "@/hooks/use-workspace"
import { Evidence, Heading, Status } from "./desk"
import { Options } from "./filters"

export function News() {
  const { watched } = useMarket()
  const watchlist = watched.map((asset) => asset.ticker.toLowerCase())
  const [category, setCategory] = useState("全部")
  const [selected, setSelected] = useState<string>()
  const items = news.filter(({ id }) => {
    if (category === "全部") return true
    if (category === "宏观") return id === "macro"
    return id !== "macro" && watchlist.includes(id)
  })
  const article = items.find(({ id }) => id === selected) ?? items[0]
  return (
    <>
      <Heading title="新闻中心" note="资产新闻与宏观动态" tag="静态样例" />
      <div className="flex items-center justify-between gap-2">
        <Options label="新闻分类" options={["全部", "关注资产", "宏观"]} value={category} onChange={setCategory} />
        <span className="text-xs text-muted-foreground">共 {items.length} 条</span>
      </div>
      {article ? (
        <Card className="grid gap-0 rounded-lg py-0 ring-border lg:grid-cols-[minmax(280px,36%)_1fr]">
          <div className="divide-y border-b lg:border-r lg:border-b-0">
            {items.map((item) => (
              <button type="button" key={item.id} aria-pressed={article === item} onClick={() => setSelected(item.id)}
                className="block w-full space-y-1.5 border-l-2 border-l-transparent p-4 text-left hover:bg-muted/60 focus-visible:outline-offset-[-3px] aria-pressed:border-l-primary aria-pressed:bg-muted">
                <span className="text-xs text-muted-foreground">{item.meta}</span>
                <strong className="block font-medium">{item.title}</strong>
              </button>
            ))}
          </div>
          <article className="space-y-4 p-5 sm:p-7" aria-live="polite">
            <Status tone={article.status === "待核验" ? "warning" : "positive"}>{article.status}</Status>
            <h2 className="text-lg font-semibold">{article.title}</h2>
            <p className="text-xs text-muted-foreground">{article.meta}</p>
            <p className="leading-7">{article.body}</p>
            <Evidence items={[["资产匹配", article.match], ["行情关联", article.impact]]} />
          </article>
        </Card>
      ) : <p className="py-8 text-center text-sm text-muted-foreground">关注币种暂无相关新闻</p>}
    </>
  )
}
