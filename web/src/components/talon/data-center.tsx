"use client"
import { HistoryJobs } from "./history-jobs"
import { Sampling } from "./sampling"
import { useSearchParams } from "next/navigation"
import { Suspense } from "react"

import Link from "next/link"
import { useState } from "react"
import { Check, ChevronDown, Save, Search } from "lucide-react"
import { Combobox } from "@base-ui/react/combobox"
import { Button } from "@/components/ui/button"
import { useApi, useAction } from "@/hooks/use-api"
import { useRadar } from "@/hooks/use-radar"
import { useMarket } from "@/hooks/use-workspace"
import { stamp, write, type Page } from "@/lib/talon"
import { Evidence, Heading, LoadState, Metrics, Panel, split, Status } from "./desk"
import { Options, useListPage } from "./filters"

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

const sourceState: Record<string, string> = {
  unavailable: "暂不可用", partial: "部分可用", degraded: "部分异常", timeout: "请求超时",
  online: "在线", ready: "已就绪", initializing: "连接中", restricted: "访问受限", offline: "离线",
  disabled: "已停用", stale: "已过期", error: "更新失败", pending: "等待刷新", ok: "正常",
}

function MonitorPool({ reload }: Readonly<{ reload: () => void }>) {
  const requested = useSearchParams().get("symbol")?.trim().toUpperCase() ?? ""
  return <MonitorSelection key={requested} requested={requested} reload={reload} />
}

function MonitorSelection({ requested, reload }: { requested: string, reload: () => void }) {
  const { instruments, current } = useMarket()
  const [symbol, setSymbol] = useState(requested)
  const asset = symbol ? instruments.find(item => item.symbol === symbol) : current ?? instruments[0]
  const path = asset ? "monitor-pool/" + asset.asset_id : null
  const plan = useApi<{ data: Plan }>(path, 30000)
  const item = plan.data?.data
  const monitored = asset && item && item.assigned >= 3
  const radar = useRadar()
  const score = radar.data?.data.find(row => row.instrument_id === asset?.id)?.spot
  const trend = useApi<{data: Record<string, string[]>}>(asset ? "bars/trends?ids=" + asset.id : null, 60000)
  const flow = useApi<{data: {complete: number, expected: number}}>(monitored ? "trade-flow?window=1h&instrument_id=" + asset.id : null, 60000)
  const book = useApi<{data: {status: string, bids?: unknown[], asks?: unknown[]}}>(monitored ? "depth?instrument_id=" + asset.id : null, 15000)
  const depth = book.data?.data
  const progress = [
    {label: "已收盘小时线", count: asset && trend.data?.data[asset.id]?.filter(Boolean).length, total: 24},
    {label: "主动成交 · 分钟", count: flow.data?.data.complete, total: 60},
    {label: "盘口展示 · 档", count: depth?.status === "OK" ? Math.min(depth.bids?.length ?? 0, depth.asks?.length ?? 0) : undefined, total: 20},
    {label: "参考分 · 历史小时", count: score?.preview_samples, total: score?.preview_minimum},
    {label: "正式分 · 大单小时", count: score?.flow_hours, total: score?.minimum_hours},
    {label: "正式分 · 分布小时", count: score?.profile_hours, total: score?.minimum_hours},
    {label: "正式分 · 盘口小时", count: score?.depth_hours, total: score?.minimum_hours},
    {label: "正式分 · 日线", count: score?.days, total: 30},
  ]
  return <Panel title="监控池" note="自选自动申请 L3 · 深度监控上限 20 个">
    <Combobox.Root items={instruments.map(entry => entry.symbol)} value={asset?.symbol ?? null}
      onValueChange={value => { if (value) setSymbol(value) }} autoHighlight>
      <Combobox.InputGroup className="flex items-center gap-2 rounded-md border px-3 focus-within:ring-2 focus-within:ring-ring">
        <Search className="size-4 text-muted-foreground" />
        <Combobox.Input type="search" aria-label="监控标的" placeholder="搜索币种或交易对" onFocus={event => event.currentTarget.select()}
          className="h-9 min-w-0 flex-1 text-sm outline-none" />
        <Combobox.Trigger aria-label="展开监控标的" className="p-1"><ChevronDown className="size-4" /></Combobox.Trigger>
      </Combobox.InputGroup>
      <Combobox.Portal><Combobox.Positioner sideOffset={4} className="z-50 w-[var(--anchor-width)]">
        <Combobox.Popup className="rounded-md border bg-popover p-1 text-sm text-popover-foreground shadow-md">
          <Combobox.Empty className="px-2 text-muted-foreground">没有匹配的交易对</Combobox.Empty>
          <Combobox.List className="max-h-64 overflow-auto">{(value: string) => (
            <Combobox.Item key={value} value={value} className="flex cursor-pointer items-center justify-between rounded-sm px-2 py-2 data-highlighted:bg-accent">
              {value}<Combobox.ItemIndicator><Check className="size-4" /></Combobox.ItemIndicator>
            </Combobox.Item>
          )}</Combobox.List>
        </Combobox.Popup>
      </Combobox.Positioner></Combobox.Portal>
    </Combobox.Root>
    <LoadState source={plan} empty={!asset && "暂无可选标的"} />
    {item && asset && <>
      <Evidence items={[
        ["申请 / 分配", "L" + item.requested + " / L" + item.assigned],
        ["深度监控", item.assigned >= 3 ? "已开启" : item.requested >= 3 ? "名额已满，正在候补" : "未开启"],
        ...Object.entries(item.markets).map(([key, market]) => [key === "SPOT" ? "现货" : "永续合约", planStates[market.state] ?? "待确认"] as const),
      ]} />
      <div className="space-y-3 border-t pt-3 text-xs tabular-nums">
        {progress.slice(0, monitored ? progress.length : 1).map(({label, count, total}) => <div key={label}>
          <div className="mb-1 flex justify-between"><span>{label}</span>
            <span>{count == null || !total ? "等待数据" : count + " / " + total + (count >= total ? " · 已达标" : " · 覆盖不足")}</span>
          </div>
          <div className="h-1 rounded bg-muted">{count != null && !!total && <div className="h-full rounded bg-primary" style={{width: Math.min(100, 100 * count / total) + "%"}} />}</div>
        </div>)}
        {!monitored && <p>主动成交、盘口和评分需要 L3 深度监控。</p>}
        {flow.data && flow.data.data.complete < 60 && <p>近一小时成交有缺口，完整窗口形成后可计算筹码分布。</p>}
        {[trend.error, flow.error, book.error, radar.error].filter(Boolean).map((message, index) => <p key={index}>{message}</p>)}
      </div>
      {monitored && score && <Sampling spot={score} />}
      <LevelForm key={item.asset_id} item={item} reload={() => { plan.refresh(); radar.refresh(); reload() }} />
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
    ...markets.map(([name, item]) => ({
      name: name === "SPOT" ? "现货" : "永续合约", type: "行情",
      status: item.catalog === "restricted" ? item.catalog : item.stream,
      detail: item.catalog === "restricted" ? "来源限制访问，持仓和费率暂停更新" : "目录 " + (sourceState[item.catalog] ?? item.catalog) + " · 报价 " + stamp(item.quote_at),
    })),
    ...feeds.map((item) => ({ ...item, type: "新闻", detail: "最近成功 " + stamp(item.success_at) })),
  ]
  const sourcesPage = useListPage("来源健康", rows.filter(row => filter === "全部" || row.type === filter), filter)
  const incidentsPage = useListPage("报价质量记录", incidents.data?.data)
  return <>
    <Heading title="数据中心" note="数据来源、监控池与报价中断" tag={stamp(snapshot?.as_of)} />
    <Metrics items={[
      ["外部采集", snapshot ? snapshot.ingestion_enabled ? "已开启" : "暂停" : "—"],
      ["在线市场", snapshot ? markets.filter(([, market]) => market.stream === "online").length : "—", "/ " + markets.length],
      ["监控池", pool.data?.data.length ?? "—", pool.data ? "深度名额剩余 " + Math.max(0, 20 - pool.data.data.filter(item => item.assigned >= 3).length) : "个资产"],
      ["未恢复记录", incidents.data?.data.filter((row) => !row.ended_at).length ?? "—"],
    ]} />
    <LoadState source={pool} />
    <div className={split}>
      <Panel title="来源健康" action={<Options label="来源筛选" options={["全部", "行情", "新闻"]} value={filter} onChange={setFilter} />}>
        <LoadState source={feed} />
        <div className="divide-y">
          {sourcesPage.rows.map((row) => (
            <article key={row.name} className="flex flex-wrap items-center justify-between gap-3 py-3">
              <div><h3 className="font-medium">{row.name}</h3><p className="text-xs text-muted-foreground">{row.detail}</p></div>
              <Status tone={["ready", "online"].includes(row.status) ? "positive" : "warning"}>{sourceState[row.status] ?? row.status}</Status>
            </article>
          ))}
        </div>
        {sourcesPage.controls}
      </Panel>
      <div id="pool" className="min-w-0 scroll-mt-20">
        <Suspense fallback={<p>加载监控池…</p>}><MonitorPool reload={pool.refresh} /></Suspense>
      </div>
    </div>
    <HistoryJobs />
    <Panel title="报价质量记录">
      <LoadState source={incidents} empty={!incidents.data?.data.length && "暂无中断记录"} />
      {incidentsPage.rows.map((row) => <div className="flex flex-wrap justify-between gap-2" key={row.id}>
        <strong>{row.market} · {row.component} · {row.state}</strong>
        <span>{stamp(row.started_at)} 至 {row.ended_at ? stamp(row.ended_at) : "当前"}</span>
      </div>)}
      {incidentsPage.controls}
    </Panel>
  </>
}
