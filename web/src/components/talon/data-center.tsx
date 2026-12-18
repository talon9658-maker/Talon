"use client"

import { useState } from "react"
import { CalendarDays, CandlestickChart, Database, Newspaper } from "lucide-react"
import { sources } from "@/data/mockData"
import { Evidence, Heading, Metrics, Panel, split, Status } from "./desk"
import { Options } from "./filters"

const icons = [CandlestickChart, Database, Newspaper, CalendarDays]

export function DataCenter() {
  const [filter, setFilter] = useState("全部")
  return (
    <>
      <Heading title="数据中心" note="数据来源、覆盖状态与采样缺口" tag="来源状态示意" />
      <Metrics items={[["可用来源", 3, "/ 4"], ["市场覆盖", "现货"], ["监控池", 4, "个资产"], ["待处理缺口", 4, "个桶"]]} />
      <div className={split}>
        <Panel title="来源健康" note="来源类型与最近成功时间" action={
          <Options label="来源筛选" options={["全部", "行情", "新闻"]} value={filter} onChange={setFilter} />
        }>
          <div className="divide-y">
            {sources.map((source, index) => {
              if (filter !== "全部" && source.type !== filter) return null
              const Icon = icons[index]
              return (
                <article key={source.title} className="flex items-center gap-3 py-4">
                  <Icon className="size-5 text-muted-foreground" />
                  <div className="flex-1">
                    <h3 className="font-medium">{source.title}</h3>
                    <p className="mt-1 text-xs leading-5 text-muted-foreground">{source.detail}</p>
                  </div>
                  <Status tone={source.status === "可用" ? "positive" : source.status === "部分覆盖" ? "warning" : "neutral"}>{source.status}</Status>
                </article>
              )
            })}
          </div>
        </Panel>
        <Panel title="监控池" note="行情与新闻来源分别统计覆盖情况">
          <Evidence items={[["行情订阅", "4 / 4 样例资产"], ["新闻映射", "3 / 4 样例资产"], ["历史缺口", "4 桶 · 待补采"]]} />
        </Panel>
      </div>
    </>
  )
}
