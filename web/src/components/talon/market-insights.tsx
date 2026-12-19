import { useState } from "react"
import type { Anomaly } from "./anomalies"
import { Save } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { useAction, useApi } from "@/hooks/use-api"
import { request, stamp, write, type Page } from "@/lib/talon"
import { Evidence, LoadState, Panel } from "./desk"
import { Options } from "./filters"

interface Breadth {
  state: string
  latest?: { eligible: number, universe: number, up: number, down: number }
}

export function MarketOverview({ query }: Readonly<{query: string}>) {
  const breadth = useApi<Breadth>("market-breadth", 60000)
  const latest = breadth.data?.latest
  const [open, setOpen] = useState(false)
  const catalog = useApi<Page<{id: string, ticker: string, watched: boolean}>>(open ? "assets?limit=50&q=" + encodeURIComponent(query.trim()) : null)
  return <div className="flex flex-wrap items-center gap-3 text-xs text-muted-foreground">
    <LoadState source={breadth} />
    {latest && <span>广度扫描 {latest.eligible} / {latest.universe} · {breadth.data?.state === "sources_unavailable" ? "数据源不足" : "上涨 " + latest.up + " · 下跌 " + latest.down}</span>}
    <Button size="xs" variant="outline" aria-expanded={open} onClick={() => setOpen(!open)}>跨市场资产目录</Button>
    {open && <div className="w-full"><LoadState source={catalog} empty={!catalog.data?.data.length && "未找到资产"} />
      {catalog.data?.data.map(item => <span key={item.id} className="mr-3 inline-block py-1">{item.ticker}{item.watched && " ★"}</span>)}
      {catalog.data?.next_cursor && <span>仅显示前 50 项</span>}
    </div>}
  </div>
}

async function latestFeatures(id: string, signal: AbortSignal) {
  const to = Math.floor(Date.now() / 300000) * 300000
  const result = await request<Page<{ open_at: number, return?: number }>>("features?interval=5m&ids=I01&instrument_id=" + id + "&from=" + (to - 300000) + "&to=" + to, { signal })
  return result.data[0] ?? null
}

interface InsightsProps {
  events: Anomaly[]
  inactive?: string
  id: string
  asset: string
  perpetual?: string
}

const qualityLabels: Record<string, string> = {
  OK: "正常", STALE: "数据已过期", GAP: "存在断档", WARMUP: "正在同步", HISTORICAL_UNAVAILABLE: "无历史盘口",
}

export function qualityText(status?: string) {
  return status ? qualityLabels[status] ?? "数据暂不可用" : "读取中"
}

export function MarketInsights({ id, asset, perpetual, inactive }: Readonly<InsightsProps>) {
  const [window, setWindow] = useState("1h")
  const depth = useApi<{data: {bid?: number, ask?: number, status: string}}>("depth?instrument_id=" + id, 10000)
  const flow = useApi<{data: {net?: string, buy?: string, sell?: string, complete: number, expected: number, status: string}}>(
    "trade-flow?instrument_id=" + id + "&window=" + window, 60000)
  const feature = useApi(id, 60000, latestFeatures)
  const contracts = useApi<Page<{open_interest: string, funding_rate: string}> & {quality: string}>(
    perpetual ? "derivatives?limit=1&instrument_id=" + perpetual : null, 60000)
  const tags = useApi<{revision: number, tags: string[]}>("sector-tags/" + asset)
  const action = useAction()
  const book = depth.data?.data
  const trade = flow.data?.data
  const sample = contracts.data?.data[0]
  const pending = !trade ? "读取中" : trade.complete === 0 ? "等待完整成交分钟" : "窗口内成交不完整"
  return <div className="grid gap-4 lg:grid-cols-2">
    <Panel title="盘口与资金流" action={<Options label="成交窗口" options={["1h", "4h", "24h"]} value={window} onChange={setWindow} />}>
      <LoadState source={depth} /><LoadState source={flow} />
      <Evidence items={[
        ["买一 / 卖一", inactive ?? (book?.status === "OK" ? [book.bid, book.ask].join(" / ") : qualityText(book?.status))],
        ["主动买入 / 卖出", trade?.buy != null && trade.sell != null ? [trade.buy, trade.sell].join(" / ") : inactive ?? pending],
        ["净流入", trade?.net ?? inactive ?? pending],
        ["成交覆盖", trade && trade.complete + " / " + trade.expected + " 分钟 · " + (inactive ? "已暂停" : qualityText(trade.status))],
      ]} />
    </Panel>
    <Panel title="行情指标与板块" note={feature.data && "5m 开盘时间 · " + stamp(feature.data.open_at)}>
      <LoadState source={feature} /><LoadState source={contracts} />
      <Evidence items={[
        ["5m 收益率", feature.data?.return == null ? "—" : (feature.data.return * 100).toFixed(3) + "%"],
        ...(perpetual && sample ? [
          ["永续持仓量", sample.open_interest] as const,
          ["资金费率", (Number(sample.funding_rate) * 100).toFixed(4) + "% · " + qualityText(contracts.data?.quality)] as const,
        ] : []),
      ]} />
      <LoadState source={tags} />
      {tags.data && <form className="flex gap-2" key={tags.data.revision} onSubmit={event => {
        event.preventDefault()
        const values = String(new FormData(event.currentTarget).get("tags")).split(/[,，]/).map(tag => tag.trim()).filter(Boolean)
        void action.run(async () => {
          await write("sector-tags/" + asset, { tags: values, revision: tags.data?.revision }, "PUT").finally(tags.refresh)
        }, "板块已更新")
      }}>
        <Input name="tags" aria-label="板块标签" placeholder="板块标签，逗号分隔" defaultValue={tags.data.tags.join(", ")} />
        <Button type="submit" variant="outline" disabled={action.busy}><Save />保存</Button>
      </form>}
      <span role="status">{action.notice}</span>
    </Panel>
  </div>
}
