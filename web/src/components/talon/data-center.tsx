"use client"
import { HistoryJobs } from "./history-jobs"
import { DepthHistoryImport } from "./depth-history-import"
import { Sampling } from "./sampling"
import { useSearchParams } from "next/navigation"
import { Suspense } from "react"

import Link from "next/link"
import { useState } from "react"
import { Check, ChevronDown, Save, Search } from "lucide-react"
import { Combobox } from "@base-ui/react/combobox"
import { Button } from "@/components/ui/button"
import { Switch } from "@/components/ui/switch"
import { useApi, useAction } from "@/hooks/use-api"
import { useRadar } from "@/hooks/use-radar"
import { useMarket } from "@/hooks/use-workspace"
import { stamp, write, type Page } from "@/lib/talon"
import { Evidence, Heading, LoadState, Metrics, Panel, split, Status } from "./desk"
import { Options, useListPage } from "./filters"

interface MarketSource {
  enabled: boolean
  stream: string
  catalog: string
  quote_at?: number
  http_status?: Record<string, number>
}

interface Sources {
  as_of: number
  ingestion_enabled: boolean
  markets: Record<string, MarketSource>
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
  paused: "已暂停", connecting: "连接中", rate_limited: "请求受限",
}

const qualityComponent: Record<string, string> = {
  stream: "行情推送", catalog: "交易目录", snapshot: "行情快照",
}
const qualityState: Record<string, string> = {
  healthy: "正常", stale: "报价过期", offline: "离线", restricted: "访问受限",
  rate_limited: "请求受限", timeout: "请求超时", error: "更新失败",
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
  return <Panel title="监控池" note="监控计划包含所有纳入采集的资产 · L3 才启用深度与正式评分 · L3 上限 20 个">
    <Combobox.Root items={instruments.map(entry => entry.symbol)} value={asset?.symbol ?? null}
      onValueChange={value => { if (value) setSymbol(value) }} autoHighlight>
      <Combobox.InputGroup className="flex items-center gap-2 rounded-md border px-3 focus-within:ring-2 focus-within:ring-ring">
        <Search className="size-4 text-muted-foreground" />
        <Combobox.Input type="search" aria-label="监控标的" placeholder="搜索币种或交易对" onFocus={event => event.currentTarget.select()}
          className="h-9 min-w-0 flex-1 text-sm outline-none" />
        <Combobox.Trigger aria-label="展开监控标的" className="p-1"><ChevronDown className="size-4" /></Combobox.Trigger>
      </Combobox.InputGroup>
      <Combobox.Portal><Combobox.Positioner sideOffset={4} className="z-50 w-(--anchor-width)">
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
        {progress.slice(0, monitored ? progress.length : 1).map(({label, count, total}) => <div key={label} title={progressHelp[label]}>
          <div className="mb-1 flex justify-between"><span>{label}</span>
            <span>{count == null || !total ? "等待数据" : count + " / " + total + (count >= total ? " · 已达标" : " · 覆盖不足")}</span>
          </div>
          <div className="h-1 rounded bg-muted">{count != null && !!total && <div className="h-full rounded bg-primary" style={{width: Math.min(100, 100 * count / total) + "%"}} />}</div>
        </div>)}
        {!monitored && <p>主动成交、盘口和评分需要 L3 深度监控。L3 名额按申请队列分配。</p>}
        {monitored && <p className="text-muted-foreground">小时线用于价格趋势，主动成交用于买卖流与分布，盘口用于深度变化。正式评分需分别累积足够小时样本与 30 根日线，进度按此币种显示。</p>}
        {flow.data && flow.data.data.complete < 60 && <p>近一小时成交有缺口，完整窗口形成后可计算筹码分布。</p>}
        {[trend.error, flow.error, book.error, radar.error].filter(Boolean).map((message, index) => <p key={index}>{message}</p>)}
      </div>
      {monitored && score && <Sampling spot={score} />}
      <LevelForm key={item.asset_id} item={item} reload={() => { plan.refresh(); radar.refresh(); reload() }} />
      <Link className="text-sm underline" href={"/assets?instrument=" + asset.id}>查看 K 线与历史缺口</Link>
    </>}
  </Panel>
}

const progressHelp: Record<string, string> = {
  "已收盘小时线": "历史价格样本，用于趋势与区间分析",
  "主动成交 · 分钟": "最近一小时内已完整采集的分钟数",
  "盘口展示 · 档": "当前盘口买卖两侧可展示的档位，持续更新",
  "参考分 · 历史小时": "形成低置信度参考评分所需的历史小时样本",
  "正式分 · 大单小时": "正式评分中的大额主动成交因子样本",
  "正式分 · 分布小时": "正式评分中的成交分布因子样本",
  "正式分 · 盘口小时": "正式评分中的盘口深度因子样本",
  "正式分 · 日线": "长期基线需要的日线样本，最多显示 30 天",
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

function MarketSwitch({ kind, name, enabled, locked, refresh }: Readonly<{
  kind: string, name: string, enabled: boolean, locked: boolean, refresh: () => void
}>) {
  const action = useAction()
  return <div className="flex flex-col items-end gap-1">
    <Switch aria-label={name + "采集"} checked={enabled} disabled={locked || action.busy}
      onCheckedChange={checked => action.run(async () => {
        await write("sources/markets/" + kind, {enabled: checked}, "PUT")
        refresh()
      })} />
    {action.notice && <p role="alert" className="text-xs text-destructive">{action.notice}</p>}
  </div>
}

function marketSourceDetail(source: MarketSource, online: boolean) {
  if (!source.enabled) return online ? "手动暂停采集" : "外部采集已全局暂停"
  const catalog = sourceState[source.catalog] ?? source.catalog
  const stream = sourceState[source.stream] ?? source.stream
  const catalogHTTP = source.http_status?.catalog
  const streamHTTP = source.http_status?.stream
  return "目录 " + catalog + (catalogHTTP ? "（HTTP " + catalogHTTP + "）" : "") + " · 行情 " + stream
    + (streamHTTP ? "（HTTP " + streamHTTP + "）" : "") + (source.quote_at ? " · 最近报价 " + stamp(source.quote_at) : "")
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
    ...markets.map(([kind, item]) => ({
      kind, item, name: kind === "SPOT" ? "现货" : "永续合约", type: "行情" as const,
      status: !item.enabled ? "paused" : item.catalog !== "ready" && item.stream !== "online" ? item.catalog : item.stream,
      detail: marketSourceDetail(item, !!snapshot?.ingestion_enabled),
    })),
    ...feeds.map((item) => ({ ...item, type: "新闻" as const, detail: "最近成功 " + stamp(item.success_at) })),
  ]
  const sourcesPage = useListPage("来源健康", rows.filter(row => filter === "全部" || row.type === filter), filter)
  const incidentsPage = useListPage("报价质量记录", incidents.data?.data)
  return <>
    <Heading title="数据中心" note="数据来源、监控池与报价中断" tag={stamp(snapshot?.as_of)} />
    <Metrics items={[
      ["外部采集", snapshot ? snapshot.ingestion_enabled ? "已开启" : "暂停" : "—"],
      ["在线市场", snapshot ? markets.filter(([, market]) => market.stream === "online").length : "—", "/ " + markets.length],
      ["监控计划", pool.data?.data.length ?? "—", pool.data ? "L3 深度监控 " + pool.data.data.filter(item => item.assigned >= 3).length + " 个 · 名额剩余 " + Math.max(0, 20 - pool.data.data.filter(item => item.assigned >= 3).length) : "个资产"],
      ["未恢复记录", incidents.data?.data.filter((row) => !row.ended_at).length ?? "—"],
    ]} />
    <p className="-mt-2 text-xs text-muted-foreground">“监控计划”统计已申请采集的资产。“L3 深度监控”只统计已分配深度名额的资产，因此与市场雷达的覆盖币种数可能不同。
      自选报价在行情流在线时按轮转批次核对，每批最多 20 个交易对，每 15 秒核对最多 50 个自选交易对。自选超过 50 个时会继续轮转，预计最长间隔为向上取整（自选数 ÷ 50）× 15 秒。全市场行情仍由实时推送更新。
    </p>
    <LoadState source={pool} />
    <div className={split}>
      <div id="source-health" className="min-w-0 scroll-mt-20">
      <Panel title="来源健康" action={<Options label="来源筛选" options={["全部", "行情", "新闻"]} value={filter} onChange={setFilter} />}>
        <LoadState source={feed} />
        <div className="divide-y">
          {sourcesPage.rows.map((row) => (
            <article key={row.name} className="flex flex-wrap items-center justify-between gap-3 py-3">
              <div><h3 className="font-medium">{row.name}</h3><p className="text-xs text-muted-foreground">{row.detail}</p></div>
              <div className="ml-auto flex items-start gap-3">
                <Status tone={["ready", "online"].includes(row.status) ? "positive" : "warning"}>{sourceState[row.status] ?? row.status}</Status>
                {row.type === "行情" && <MarketSwitch kind={row.kind} name={row.name} enabled={row.item.enabled}
                  locked={!snapshot?.ingestion_enabled} refresh={feed.refresh} />}
              </div>
            </article>
          ))}
        </div>
        {sourcesPage.controls}
      </Panel>
      </div>
      <div id="pool" className="min-w-0 scroll-mt-20">
        <Suspense fallback={<p>加载监控池…</p>}><MonitorPool reload={pool.refresh} /></Suspense>
      </div>
    </div>
    <div id="history-jobs" className="scroll-mt-20">
      <Suspense fallback={<p>正在读取后台历史任务…</p>}><HistoryJobs spotEnabled={snapshot?.markets.SPOT?.enabled} /></Suspense>
    </div>
    <div id="depth-history" className="scroll-mt-20">
      <Suspense><DepthHistoryImport /></Suspense>
    </div>
    <Panel title="报价质量记录">
      <LoadState source={incidents} empty={!incidents.data?.data.length && "暂无中断记录"} />
      {incidentsPage.rows.map((row) => <div className="flex flex-wrap justify-between gap-2" key={row.id}>
        <strong>{row.market === "SPOT" ? "现货" : "永续合约"} · {qualityComponent[row.component] ?? row.component} · {qualityState[row.state] ?? row.state}</strong>
        <span>{stamp(row.started_at)} 至 {row.ended_at ? stamp(row.ended_at) : "当前"}</span>
      </div>)}
      {incidentsPage.controls}
    </Panel>
  </>
}
