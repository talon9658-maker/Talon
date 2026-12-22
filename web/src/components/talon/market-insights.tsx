import { useState } from "react"
import type { Anomaly } from "./anomalies"
import Link from "next/link"
import { Area, Bar, BarChart, CartesianGrid, ComposedChart, Line, ReferenceArea, ReferenceLine, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { anomalyName, anomalyReading } from "@/lib/anomaly"
import { Save } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { useAction, useApi } from "@/hooks/use-api"
import { request, stamp, write, type Page } from "@/lib/talon"
import { Evidence, LoadState } from "./desk"
import { Options, useCursorPage, useListPage } from "./filters"

interface Breadth {
  state: string
  latest?: { eligible: number, universe: number, up: number, down: number }
}

export function MarketOverview({ query }: Readonly<{query: string}>) {
  const breadth = useApi<Breadth>("market-breadth", 60000)
  const latest = breadth.data?.latest
  const [open, setOpen] = useState(false)
  const catalog = useCursorPage<{id: string, ticker: string, watched: boolean}>("跨市场资产目录", open ? "assets?q=" + encodeURIComponent(query.trim()) : null)
  return <div className="flex flex-wrap items-center gap-3 text-xs text-muted-foreground">
    <LoadState source={breadth} />
    {latest && <span>广度扫描 {latest.eligible} / {latest.universe} · {breadth.data?.state === "sources_unavailable" ? "数据源不足" : "上涨 " + latest.up + " · 下跌 " + latest.down}</span>}
    <Button size="xs" variant="outline" aria-expanded={open} onClick={() => setOpen(!open)}>跨市场资产目录</Button>
    {open && <div className="w-full"><LoadState source={catalog} empty={!catalog.data?.data.length && "未找到资产"} />
      {catalog.data?.data.map(item => <span key={item.id} className="mr-3 inline-block py-1">{item.ticker}{item.watched && " ★"}</span>)}
      {catalog.controls}
    </div>}
  </div>
}

interface Feature {
  open_at: number
  return: number | null
  ma20: number | null
  ema20: number | null
  macd_hist: number | null
  rsi14: number | null
  atr14: number | null
  volume_ratio20: number | null
}

async function latestFeatures(id: string, signal: AbortSignal) {
  const to = Math.floor(Date.now() / 300000) * 300000
  return request<Page<Feature>>("features?ids=I01,I03,I04,I05,I06,I08,I09&interval=5m&instrument_id=" + id + "&from=" + (to - 48 * 300000) + "&to=" + to, { signal })
}

interface Level { price: number, quantity: number }
interface Book {
  status: string
  bid?: number
  ask?: number
  spread?: number
  bids?: Level[]
  asks?: Level[]
  bands?: { basis_points: number, imbalance?: number, bid_drop_5m?: number }[]
}
interface Flow {
  previous?: {complete: number, expected: number, net: string}
  data: {
    buy_share?: number
    complete: number, expected: number, net?: string, large_net?: string, buy?: string, sell?: string,
    profile_status: string, poc?: number, w70?: number, va70?: { low: number, high: number },
    bin_width?: string, bins?: { index: number, amount: string }[]
  }
  minutes: { open_at: number, net: string, status: string }[] | null
  from: number
  to: number
  session_cvd?: string
}

function flowSeries(flow?: Flow) {
  if (!flow) return []
  const minutes = new Map(flow.minutes?.map(row => [row.open_at, row]))
  let cumulative = 0
  const result = []
  for (let time = flow.from; time < flow.to; time += 60000) {
    const row = minutes.get(time)
    const net = row?.status === "OK" ? Number(row.net) : null
    cumulative = net == null ? 0 : cumulative + net
    result.push({time, inflow: net != null && net >= 0 ? net : null, outflow: net != null && net < 0 ? net : null, cvd: net == null ? null : cumulative})
  }
  return result
}

function levels(side: Level[] | undefined, bid: boolean) {
  let total = 0
  return (side ?? []).map(level => {
    total += level.quantity * level.price
    return { price: Number(level.price.toPrecision(12)), bid: bid ? total : null, ask: bid ? null : total }
  })
}

function profileSeries(trade?: Flow["data"]) {
  if (!trade?.bins?.length || !trade.bin_width || trade.profile_status !== "OK") return []
  const width = Number(trade.bin_width)
  const first = trade.bins[0].index
  const group = Math.ceil((trade.bins[trade.bins.length - 1].index - first + 1) / 32)
  const totals = new Map<number, number>()
  for (const bin of trade.bins) {
    const index = Math.floor((bin.index - first) / group) * group + first
    totals.set(index, (totals.get(index) ?? 0) + Number(bin.amount))
  }
  return Array.from(totals, ([index, amount]) => ({
    low: index * width, high: (index + group) * width,
    price: Number(((index + group / 2) * width).toPrecision(12)), amount,
  })).reverse()
}

const number = new Intl.NumberFormat("zh-CN", { maximumFractionDigits: 10 })
const compact = new Intl.NumberFormat("zh-CN", { notation: "compact" })
const tooltipStyle = { background: "var(--popover)", borderColor: "var(--border)", fontSize: 12 }
const clock = (ms: number) => stamp(ms).slice(11, 16)
const fmt = (value?: number | string | null) => value == null ? "—" : number.format(Number(value))
const percent = (value?: number | null) => value == null ? "—" : (100 * value).toFixed(2) + "%"

interface InsightsProps {
  last: number | null
  events: Anomaly[]
  inactive?: string
  onConfigureMonitor: () => void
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

export function MarketInsights({ last, id, asset, perpetual, inactive, events, onConfigureMonitor }: Readonly<InsightsProps>) {
  const [window, setWindow] = useState("1h")
  const [tab, setTab] = useState("资金分析")
  const depth = useApi<{data: Book}>(tab === "盘口深度" ? "depth?instrument_id=" + id : null, 5000)
  const trading = tab === "资金分析" || tab === "筹码分布"
  const flow = useApi<Flow>(trading ? "trade-flow?instrument_id=" + id + "&compare=previous&window=" + window : null, 60000)
  const feature = useApi(tab === "技术指标" ? id : null, 60000, latestFeatures)
  const news = useApi<Page<{id:string, articles: {url:string, title:string, published_at:number}[]}>>(
    tab === "异动与情报" ? "news-events?asset_id=" + asset : null, 60000)
  const triggerPage = useListPage("近期触发", events, id)
  const newsPage = useListPage("相关新闻", news.data?.data.filter(item => item.articles.length), id)
  const contracts = useApi<Page<{open_interest: string, funding_rate: string}> & {quality: string}>(
    perpetual && tab === "技术指标" ? "derivatives?limit=1&instrument_id=" + perpetual : null, 60000)
  const tags = useApi<{revision: number, tags: string[]}>(tab === "技术指标" ? "sector-tags/" + asset : null)
  const action = useAction()
  const book = depth.data?.data
  const band = book?.bands?.filter(item => item.basis_points <= 100 && item.imbalance != null).at(-1)
  const bandLabel = band ? band.basis_points / 100 + "% " : ""
  const trade = flow.data?.data
  const series = flowSeries(flow.data)
  const bins = profileSeries(trade)
  const sample = contracts.data?.data[0]
  const latest = feature.data?.data.at(-1)
  const previous = flow.data?.previous
  const delta = trade?.net && previous?.net && previous.complete === previous.expected && trade.complete === trade.expected
    ? Number(trade.net) - Number(previous.net) : null
  const buy = trade?.buy_share
  const bids = levels(book?.bids, true)
  const asks = levels(book?.asks, false)
  const bidTotal = bids.at(-1)?.bid ?? 0
  const askTotal = asks.at(-1)?.ask ?? 0
  const bidShare = book?.status === "OK" && bidTotal + askTotal > 0 ? bidTotal / (bidTotal + askTotal) : null
  const currentBin = bins.find(bin => last != null && last >= bin.low && last < bin.high)
  const peak = bins.find(bin => trade?.poc != null && trade.poc >= bin.low && trade.poc < bin.high)
  const valueArea = bins.filter(bin => trade?.va70 && bin.low < trade.va70.high && bin.high > trade.va70.low)
  const coverage = trade && trade.complete + " / " + trade.expected + " 分钟"
  const prior = feature.data?.data.at(-2)
  const momentum = latest?.macd_hist != null && prior?.macd_hist != null && latest.open_at - prior.open_at === 300000
    ? latest.macd_hist - prior.macd_hist : null
  const columns = "grid min-w-0 gap-5 lg:grid-cols-[minmax(0,2fr)_minmax(260px,1fr)]"
  return <Tabs value={tab} onValueChange={value => setTab(String(value))} className="min-w-0 gap-4 border-t pt-4">
    <div className="flex flex-wrap items-center justify-between gap-3">
      <div className="max-w-full overflow-x-auto"><TabsList variant="line">
        {["资金分析", "筹码分布", "盘口深度", "技术指标", "异动与情报"].map(label => <TabsTrigger key={label} value={label}>{label}</TabsTrigger>)}
      </TabsList></div>
      {trading && <Options label="成交窗口" options={["1h", "4h", "24h"]} value={window} onChange={setWindow} />}
    </div>
    {(trading || tab === "盘口深度") && inactive && <Button variant="link" size="sm" className="h-auto justify-start px-0" onClick={onConfigureMonitor}>{inactive} · 配置监控</Button>}
    {trading && <LoadState source={flow} />}
    <TabsContent value="资金分析" className={columns}>
      <div className="min-w-0">
        <p className="mb-3 text-xs text-muted-foreground">分钟净流入 · 左轴 / 连续区间累计净额 · 右轴 · USDT</p>
        {!!trade?.complete && <ResponsiveContainer width="100%" height={245}>
          <ComposedChart data={series} barGap="-100%">
            <CartesianGrid vertical={false} stroke="var(--border)" />
            <XAxis dataKey="time" tickFormatter={clock} minTickGap={38} fontSize={11} />
            <YAxis tickFormatter={compact.format} fontSize={11} /><YAxis yAxisId="cvd" orientation="right" tickFormatter={compact.format} fontSize={11} />
            <Tooltip contentStyle={tooltipStyle} labelFormatter={value => stamp(Number(value))} />
            <Bar dataKey="inflow" name="净流入" fill="var(--color-emerald-500)" isAnimationActive={false} />
            <Bar dataKey="outflow" name="净流出" fill="var(--color-rose-500)" isAnimationActive={false} />
            <Line dataKey="cvd" yAxisId="cvd" name="累计净额" stroke="var(--foreground)" dot={false} isAnimationActive={false} />
          </ComposedChart>
        </ResponsiveContainer>}
        {trade && trade.complete < trade.expected && <p className="text-xs text-muted-foreground">成交覆盖 {coverage}，缺口后重新累计</p>}
      </div>
      <div className="space-y-2 text-xs tabular-nums">
        {buy != null && <>
          <div className="flex justify-between"><span>主动买入 {percent(buy)}</span><span>主动卖出 {percent(1 - buy)}</span></div>
          <div className="h-2 overflow-hidden rounded bg-rose-500"><div className="h-full bg-emerald-500" style={{width: buy * 100 + "%"}} /></div>
        </>}
        {delta != null ? <p>净额较上一窗口 {delta > 0 ? "+" : ""}{fmt(delta)} USDT</p> : previous && <p>上期成交覆盖 {previous.complete} / {previous.expected} 分钟</p>}
        <Evidence items={[["主动买入", fmt(trade?.buy)], ["主动卖出", fmt(trade?.sell)], ["净流入", fmt(trade?.net)],
        ["大单净流入", fmt(trade?.large_net)], ["累计净额 · 北京时间 08:00 起", fmt(flow.data?.session_cvd)], ["成交覆盖", coverage]]} />
      </div>
    </TabsContent>
    <TabsContent value="筹码分布" className={columns}>
      <div className="min-w-0">
        <p className="mb-3 text-xs text-muted-foreground">按成交量估算 · 价格区间中点 / 成交数量</p>
        {!!bins.length && <ResponsiveContainer width="100%" height={320}>
          <BarChart data={bins} layout="vertical">
            <XAxis type="number" fontSize={11} tickFormatter={compact.format} />
            <YAxis dataKey="price" type="category" width={90} fontSize={11} />
            <Tooltip contentStyle={tooltipStyle} cursor={{fill:"var(--muted)"}} />
            {!!valueArea.length && <ReferenceArea y1={valueArea[0].price} y2={valueArea.at(-1)?.price} fill="var(--primary)" fillOpacity={.12} />}
            {peak && <ReferenceLine y={peak.price} stroke="var(--color-amber-500)" strokeWidth={2} />}
            {currentBin && <ReferenceLine y={currentBin.price} stroke="var(--foreground)" strokeDasharray="4 3" />}
            <Bar dataKey="amount" name="成交量" fill="var(--primary)" opacity={0.75} isAnimationActive={false} />
          </BarChart>
        </ResponsiveContainer>}
        {!!bins.length && <p className="text-xs text-muted-foreground">橙线 · 最大成交价位　底色 · 70% 价值区间　{last == null ? "等待实时报价" : (currentBin ? "虚线 · 现价 " : "现价未落入成交分箱 · ") + fmt(last)}</p>}
        {trade && !bins.length && <p>{trade.complete < trade.expected ? "成交覆盖不足 · " + coverage : "当前窗口的成交分箱无法合并"}</p>}
      </div>
      <Evidence items={[["最大成交价位 POC", fmt(trade?.poc)], ["70% 价值区间", trade?.va70 ? fmt(trade.va70.low) + " 至 " + fmt(trade.va70.high) : "—"],
        ["价值区间相对宽度", percent(trade?.w70)], ["成交覆盖", coverage]]} />
    </TabsContent>
    <TabsContent value="盘口深度" className={columns}>
      <div className="min-w-0">
        <LoadState source={depth} />
        <p className="mb-3 text-xs text-muted-foreground">买卖各 20 档 · 累计挂单额 · USDT</p>
        {book?.status === "OK" ? <ResponsiveContainer width="100%" height={250}>
          <ComposedChart data={[...bids.reverse(), ...asks]}>
            <XAxis type="number" dataKey="price" domain={["dataMin", "dataMax"]} fontSize={11} minTickGap={25} />
            <YAxis tickFormatter={compact.format} fontSize={11} />
            <Tooltip contentStyle={tooltipStyle} />
            <Area dataKey="bid" type="stepBefore" name="累计买盘" stroke="var(--color-emerald-500)" fill="var(--color-emerald-500)" isAnimationActive={false} />
            <Area dataKey="ask" type="stepAfter" name="累计卖盘" stroke="var(--color-rose-500)" fill="var(--color-rose-500)" isAnimationActive={false} />
          </ComposedChart>
        </ResponsiveContainer> : qualityText(book?.status)}
      </div>
      <div className="text-xs tabular-nums">
        {bidShare != null && <>
          <div className="mb-2 flex justify-between"><span>买盘 {percent(bidShare)}</span><span>卖盘 {percent(1 - bidShare)}</span></div>
          <div className="h-2 overflow-hidden rounded bg-rose-500"><div className="h-full bg-emerald-500" style={{width: bidShare * 100 + "%"}} /></div>
        </>}
        <Evidence items={[["买一 / 卖一", fmt(book?.bid) + " / " + fmt(book?.ask)], ["相对价差", book?.spread == null ? "—" : fmt(book.spread * 100) + "%"],
        [bandLabel + "深度买卖失衡", band ? percent(band.imbalance) : "等待深度覆盖"], [bandLabel + "买盘 5 分钟变化", band?.bid_drop_5m == null ? "等待连续采样" : percent(band.bid_drop_5m)]]} />
      </div>
    </TabsContent>
    <TabsContent value="技术指标" className={columns}>
      <div className="min-w-0">
        <LoadState source={feature} empty={!latest && "等待已收盘的 5 分钟 K 线"} />
        <p className="mb-3 text-xs text-muted-foreground">5 分钟 · 相对强弱指数 RSI14 · {stamp(latest?.open_at)}</p>
        {latest && <ResponsiveContainer width="100%" height={230}>
          <ComposedChart data={feature.data?.data}>
            <XAxis dataKey="open_at" tickFormatter={clock} minTickGap={28} fontSize={11} />
            <YAxis domain={[0,100]} width={36} fontSize={11} />
            <Tooltip contentStyle={tooltipStyle} labelFormatter={value => stamp(Number(value))} />
            <Line dataKey="rsi14" name="RSI14" stroke="var(--foreground)" dot={false} isAnimationActive={false} />
          </ComposedChart>
        </ResponsiveContainer>}
      </div>
      <div>
        <LoadState source={contracts} />
        <Evidence items={[["5m 收益率", percent(latest?.return)], ["均线 / 指数均线 (20)", fmt(latest?.ma20) + " / " + fmt(latest?.ema20)],
          ["现价偏离指数均线", last != null && latest?.ema20 ? percent(last / latest.ema20 - 1) : "等待报价和均线"],
          ["MACD 动量柱", fmt(latest?.macd_hist) + (momentum == null ? "" : momentum > 0 ? " · 较前值上升" : momentum < 0 ? " · 较前值下降" : " · 持平")],
          ["平均真实波幅 ATR14", fmt(latest?.atr14)],
          ["相对 20 期均量", latest?.volume_ratio20 != null ? latest.volume_ratio20.toFixed(2) + " 倍" : "待采样"],
          ...(sample ? [["永续持仓量", sample.open_interest] as const, ["资金费率", percent(Number(sample.funding_rate)) + " · " + qualityText(contracts.data?.quality)] as const] : []),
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
      </div>
    </TabsContent>
    <TabsContent value="异动与情报" className="grid gap-6 lg:grid-cols-2">
      <div className="min-w-0 divide-y">
        <h3 className="pb-2 font-medium">近期触发 · {events.length} 条</h3>
        {triggerPage.rows.map(event => <Link key={event.id} className="flex flex-wrap justify-between gap-2 py-3 hover:underline" href={"/radar?anomaly=" + event.id + "#anomalies"}>
          <span>{anomalyName(event.kind)} · {anomalyReading(event)}</span><time>{stamp(event.observed_at)}</time>
        </Link>)}
        {triggerPage.controls}
      </div>
      <div className="min-w-0 divide-y">
        <h3 className="pb-2 font-medium">相关新闻</h3>
        <LoadState source={news} empty={!news.data?.data.length && "暂无关联新闻"} />
        {newsPage.rows.map(item => <a key={item.id} className="block py-3 hover:underline" href={item.articles[0].url} target="_blank" rel="noreferrer">
          <time className="block text-xs text-muted-foreground">{stamp(item.articles[0].published_at)}</time>{item.articles[0].title}
        </a>)}
        {newsPage.controls}
      </div>
    </TabsContent>
  </Tabs>
}
