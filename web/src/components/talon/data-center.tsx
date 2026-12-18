"use client"
import { HistoryJobs } from "./history-jobs"

import Link from "next/link"
import { useState } from "react"
import { Save } from "lucide-react"
import { Button } from "@/components/ui/button"
import { useApi, useAction } from "@/hooks/use-api"
import { useMarket } from "@/hooks/use-workspace"
import { stamp, write, type Page } from "@/lib/talon"
import { Evidence, Heading, LoadState, Metrics, Panel, split, Status } from "./desk"
import { FilterSelect, Options } from "./filters"

interface Sources {
  as_of: number
  ingestion_enabled: boolean
  markets: Record<string, { stream: string, catalog: string, quote_at?: number }>
  feeds: { name: string, status: string, success_at: number }[]
}
interface Plan {
  ticker: string
  asset_id: string
  requested: number
  assigned: number
  markets: Record<string, { state: string }>
}
interface Incident {
  id: string
  market: string
  component: string
  state: string
  started_at: number
  ended_at: number | null
}

const planStates: Record<string, string> = {
  selected: "已分配", no_trading_instrument: "暂无可用交易对", collector_capacity: "采集名额已满",
  level1: "基础行情", pool_capacity: "监控池已满",
}

function MonitorPool({ reload }: Readonly<{ reload: () => void }>) {
  const { instruments, current } = useMarket()
  const [symbol, setSymbol] = useState("")
  const asset = instruments.find((item) => item.symbol === symbol) ?? current ?? instruments[0]
  const path = asset ? "monitor-pool/" + asset.asset_id : null
  const plan = useApi<{ data: Plan }>(path, 30000)
  const item = plan.data?.data
  return <Panel title="监控池" note="自选自动申请 L3 · 深度监控上限 20 个">
    {asset && <FilterSelect label="监控标的" options={instruments.map((entry) => entry.symbol)} value={asset.symbol} onChange={setSymbol} />}
    <LoadState source={plan} empty={!asset && "暂无可选标的"} />
    {item && <>
      <Evidence items={[
        ["申请 / 分配", "L" + item.requested + " / L" + item.assigned],
        ["深度监控", item.assigned >= 3 ? "已开启" : item.requested >= 3 ? "名额已满，正在候补" : "未开启"],
        ...Object.entries(item.markets).map(([key, market]) => [key === "SPOT" ? "现货" : "永续合约", planStates[market.state] ?? "待确认"] as const),
      ]} />
      <LevelForm key={item.asset_id} item={item} reload={() => { plan.refresh(); reload() }} />
      <Link className="text-sm underline" href={"/assets?instrument=" + asset.id}>查看 K 线与历史缺口</Link>
    </>}
  </Panel>
}

function LevelForm({ item, reload }: Readonly<{ item: Plan, reload: () => void }>) {
  const [level, setLevel] = useState("L" + item.requested)
  const action = useAction()
  return <>
    <Options label="监控等级" options={["L1", "L2", "L3", "L4"]} value={level} onChange={setLevel} />
    <Button variant="outline" disabled={action.busy} onClick={() => action.run(async () => {
      await write("monitor-pool/" + item.asset_id + "/" + level.slice(1), undefined, "PUT")
      reload()
    }, item.ticker + (level === "L1" ? " 已解除手动固定" : " 已申请 " + level))}><Save />{level === "L1" ? "解除手动固定" : "保存监控等级"}</Button>
    <span role="status">{action.notice}</span>
  </>
}

export function DataCenter() {
  const [filter, setFilter] = useState("全部")
  const feed = useApi<Sources>("sources", 30000)
  const pool = useApi<Page<Plan>>("monitor-pool", 30000)
  const incidents = useApi<Page<Incident>>("quote-quality-incidents", 30000)
  const snapshot = feed.data
  const markets = Object.entries(snapshot?.markets ?? {})
  const feeds = snapshot?.feeds ?? []
  const rows = [
    ...markets.map(([name, item]) => ({ name, type: "行情", status: item.stream, detail: "目录 " + item.catalog + " · 报价 " + stamp(item.quote_at) })),
    ...feeds.map((item) => ({ ...item, type: "新闻", detail: "最近成功 " + stamp(item.success_at) })),
  ]
  return <>
    <Heading title="数据中心" note="数据来源、监控池与报价中断" tag={stamp(snapshot?.as_of)} />
    <Metrics items={[
      ["外部采集", snapshot ? snapshot.ingestion_enabled ? "已开启" : "暂停" : "—"],
      ["在线市场", snapshot ? markets.filter(([, market]) => market.stream === "online").length : "—", "/ " + markets.length],
      ["监控池", pool.data?.data.length ?? "—", "个资产"],
      ["未恢复记录", incidents.data?.data.filter((row) => !row.ended_at).length ?? "—"],
    ]} />
    <LoadState source={pool} />
    <div className={split}>
      <Panel title="来源健康" action={<Options label="来源筛选" options={["全部", "行情", "新闻"]} value={filter} onChange={setFilter} />}>
        <LoadState source={feed} />
        <div className="divide-y">
          {rows.filter((row) => filter === "全部" || row.type === filter).map((row) => (
            <article key={row.name} className="flex flex-wrap items-center justify-between gap-3 py-3">
              <div><h3 className="font-medium">{row.name}</h3><p className="text-xs text-muted-foreground">{row.detail}</p></div>
              <Status tone={["ready", "online"].includes(row.status) ? "positive" : "warning"}>{row.status}</Status>
            </article>
          ))}
        </div>
      </Panel>
      <MonitorPool reload={pool.refresh} />
    </div>
    <HistoryJobs />
    <Panel title="报价质量记录">
      <LoadState source={incidents} empty={!incidents.data?.data.length && "暂无中断记录"} />
      {incidents.data?.data.map((row) => <div className="flex flex-wrap justify-between gap-2" key={row.id}>
        <strong>{row.market} · {row.component} · {row.state}</strong>
        <span>{stamp(row.started_at)} 至 {row.ended_at ? stamp(row.ended_at) : "当前"}</span>
      </div>)}
    </Panel>
  </>
}
