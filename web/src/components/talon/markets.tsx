"use client"

import Link from "next/link"
import { useState } from "react"
import { Line, LineChart, ResponsiveContainer, Treemap, YAxis } from "recharts"
import { useApi } from "@/hooks/use-api"
import { Options, useListPage } from "./filters"
import { Search } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { request, stamp } from "@/lib/talon"
import { useMarket, useWorkspace } from "@/hooks/use-workspace"
import { Heading, LoadState, Panel, Status } from "./desk"
import { assetHref, Change, Coin, formatPrice, formatVolume } from "./quote"
import { MarketOverview } from "./market-insights"

interface TrendPage { data: Record<string, string[]>, from: number, to: number }
const trendPages = new Map<string, {page: TrendPage, expires: number}>()

async function loadTrends(path: string, signal: AbortSignal) {
  const cached = trendPages.get(path)
  if (cached && cached.expires > Date.now()) return cached.page
  const page = await request<TrendPage>(path, {signal})
  if (trendPages.size >= 8) trendPages.delete(trendPages.keys().next().value!)
  trendPages.set(path, {page, expires: Math.min(Date.now() + 55000, page.to + 3600000)})
  return page
}

export function Markets() {
  const { query, setQuery } = useWorkspace()
  const { instruments: pool, quotes, fresh, usingSnapshot, watched, error, loading, refresh } = useMarket()
  const rows = pool.filter(({ ticker, symbol }) => (ticker + " " + symbol).toLowerCase().includes(query.toLowerCase().trim()))
  const [view, setView] = useState("列表")
  const valid = rows.flatMap(asset => {
    const quote = quotes.get(asset.id)
    if (asset.status !== "TRADING" || (!fresh && !usingSnapshot) || quote?.quality !== "OK") return []
    if (!quote.last?.trim() || !Number.isFinite(Number(quote.last)) || Number(quote.last) <= 0) return []
    if (!quote.change_24h?.trim() || !Number.isFinite(Number(quote.change_24h))) return []
    if (!quote.quote_volume?.trim() || !Number.isFinite(Number(quote.quote_volume)) || Number(quote.quote_volume) < 0) return []
    return [{asset, change: Number(quote.change_24h), volume: Number(quote.quote_volume)}]
  })
  const direction = view === "涨幅榜" ? 1 : view === "跌幅榜" ? -1 : 0
  const ranked = direction ? valid.filter(item => item.change * direction > 0)
    .sort((a, b) => (b.change - a.change) * direction || a.asset.symbol.localeCompare(b.asset.symbol))
    .map(item => item.asset) : valid.map(item => item.asset)
  const page = useListPage("现货市场", ranked, view + query)
  const ids = page.rows.map(asset => asset.id).join(",")
  const trends = useApi(view === "列表" && ids ? "bars/trends?ids=" + ids : null, 60000, loadTrends)
  const heat = valid.filter(item => item.volume > 0).sort((a, b) => b.volume - a.volume)
  const largest = heat[0]?.volume ?? 0
  const falling = valid.filter(item => item.change < 0).length
  const rising = valid.filter(item => item.change > 0).length
  return (
    <>
      <Heading title="市场监控" note="现货价格、24 小时涨跌与数据质量" tag={usingSnapshot ? "Binance · 现货行情快照" : "Binance · 现货"} />
      <div className="space-y-2 text-xs tabular-nums">
        <div className="flex flex-wrap justify-between gap-2">
          <span>24h 涨跌分布 · 有效报价 {valid.length} / {rows.length}</span>
          {!!valid.length && <span>上涨 {rising}（{(100 * rising / valid.length).toFixed(1)}%） · 平盘 {valid.length - rising - falling} · 下跌 {falling}</span>}
        </div>
        <div className="flex h-2 overflow-hidden rounded bg-muted">
          {!!valid.length && <><span className="bg-emerald-500" style={{width: rising / valid.length * 100 + "%"}} />
            <span className="ml-auto bg-rose-500" style={{width: falling / valid.length * 100 + "%"}} /></>}
        </div>
      </div>
      <MarketOverview query={query} />
      <Panel title="现货市场" note={"仅展示有效报价 · 已关注 " + watched.length + " 个资产"} action={
        <div className="relative w-full sm:w-56">
          <Search className="pointer-events-none absolute top-2 left-2.5 size-4 text-muted-foreground" />
          <Input type="search" value={query} onChange={event => setQuery(event.target.value)}
            className="pl-8" placeholder="搜索币种或交易对" aria-label="搜索币种或交易对" />
        </div>
      }>
        <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
          <Options label="行情视图" options={["列表", "涨幅榜", "跌幅榜", "热力图"]} value={view} onChange={setView} />
          {view !== "热力图" ? page.controls : <span>面积 · 24h 成交额　颜色 · 涨跌幅　{heat.length} 个交易对</span>}
        </div>
        {direction !== 0 ? <>
          <Table aria-label={"24h " + view} className="tabular-nums">
            <TableHeader><TableRow>
              <TableHead>名次</TableHead><TableHead>交易对</TableHead>
              <TableHead className="text-right">24h 涨跌</TableHead>
              <TableHead className="text-right">最新价</TableHead>
              <TableHead className="text-right">24h 成交额</TableHead>
            </TableRow></TableHeader>
            <TableBody>{page.rows.map((asset, index) => {
              const quote = quotes.get(asset.id)
              return <TableRow key={asset.id}>
                <TableCell className="w-14 text-muted-foreground">{page.offset + index + 1}</TableCell>
                <TableCell><Link className="flex items-center gap-2 font-medium hover:underline" href={assetHref(asset)}>
                  <Coin asset={asset} />{asset.symbol}
                </Link></TableCell>
                <TableCell className="text-right"><Change quote={quote} /></TableCell>
                <TableCell className="text-right">{formatPrice(quote?.last, asset.tick)}</TableCell>
                <TableCell className="text-right">{formatVolume(quote?.quote_volume)}</TableCell>
              </TableRow>
            })}</TableBody>
          </Table>
          {valid.length > 0 && !ranked.length && <p role="status" className="py-4 text-center text-sm text-muted-foreground">
            {direction > 0 ? "暂无上涨交易对" : "暂无下跌交易对"}
          </p>}
        </> : view === "热力图" ? (heat.length ? <ResponsiveContainer width="100%" height={460}>
          <Treemap data={heat} dataKey="volume" isAnimationActive={false} content={({depth, index, x, y, width, height}) => {
            const item = heat[index]
            if (!depth || !item || width < 1 || height < 1) return <g />
            const label = item.asset.ticker
            const change = (item.change > 0 ? "+" : "") + (item.change * 100).toFixed(2) + "%"
            const description = item.asset.symbol + " · " + change + " · " + item.volume.toLocaleString() + " USDT"
            const color = item.change > 0 ? "var(--color-emerald-500)" : item.change < 0 ? "var(--color-rose-500)" : "var(--muted-foreground)"
            return <a href={assetHref(item.asset)} aria-label={description} className="hover:opacity-80">
              <title>{description}</title>
              <rect x={x} y={y} width={width} height={height} stroke="var(--background)" fill={color} fillOpacity={Math.min(.65, .16 + Math.abs(item.change) * 4)} />
              {width > label.length * 10 + 8 && height > 22 && <text x={x + width / 2} y={y + height / 2 + 4} textAnchor="middle" fontSize={12} fill="var(--foreground)">
                <tspan dy={height > 46 && width > 70 ? -8 : 0}>{label}</tspan>
                {height > 46 && width > 70 && <tspan x={x + width / 2} dy={17}>{change}</tspan>}
              </text>}
            </a>
          }} />
        </ResponsiveContainer> : <p>暂无有效成交额</p>) : <>
        <LoadState source={trends} />
        <Table className="min-w-[58rem] table-fixed tabular-nums">
          <colgroup>
            <col className="w-[15%]" />
            <col className="w-[14%]" />
            <col className="w-[14%]" />
            <col className="w-[14%]" />
            <col className="w-[15%]" />
            <col className="w-[18%]" />
            <col className="w-[10%]" />
          </colgroup>
          <TableHeader>
            <TableRow>
              <TableHead>资产</TableHead><TableHead className="text-right">价格</TableHead>
              <TableHead className="text-right">24h 涨跌</TableHead><TableHead className="text-right">24h 成交额</TableHead><TableHead className="text-center">24 根小时线</TableHead>
              <TableHead className="text-center">状态</TableHead><TableHead><span className="sr-only">操作</span></TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {page.rows.map((asset) => {
              const quote = quotes.get(asset.id)
              const closes = trends.data?.data[asset.id] ?? []
              const count = closes.filter(Boolean).length
              const ready = (fresh || usingSnapshot) && quote?.quality === "OK"
              return (
                <TableRow key={asset.id}>
                  <TableCell>
                    <div className="flex items-center gap-2">
                      <Coin asset={asset} />
                      <div className="min-w-0 truncate font-medium" title={asset.symbol}>
                        {asset.ticker} {asset.watched && "★"}
                        <p className="truncate text-xs text-muted-foreground">{asset.symbol}</p>
                      </div>
                    </div>
                  </TableCell>
                  <TableCell className="truncate text-right" title={quote?.last}>{formatPrice(quote?.last, asset.tick)}</TableCell>
                  <TableCell className="text-right [&_[data-slot=badge]]:min-w-22"><Change quote={quote} /></TableCell>
                  <TableCell className="truncate text-right" title={quote?.quote_volume}>{formatVolume(quote?.quote_volume)}
                    <div className="mt-1 h-1 rounded bg-muted">
                      {ready && largest > 0 && <div className="h-full rounded bg-primary/60" style={{width: Number(quote.quote_volume) / largest * 100 + "%"}} />}
                    </div>
                  </TableCell>
                  <TableCell className="text-center text-xs text-muted-foreground" title={"已收盘 " + count + " / 24"}>
                    {count >= 2 ? <LineChart width={112} height={34} data={closes.map(close => ({price: close ? Number(close) : null}))}>
                      <YAxis hide domain={["dataMin", "dataMax"]} />
                      <Line dataKey="price" dot={count < 12} stroke="var(--foreground)" isAnimationActive={false} />
                    </LineChart> : trends.loading ? "读取中" : count + " / 24"}
                  </TableCell>
                  <TableCell className="text-center [&_[data-slot=badge]]:w-18">
                    <Status tone={ready ? "positive" : "warning"}>{ready ? (usingSnapshot ? "快照" : "正常") : quote ? "已过期" : "暂无报价"}</Status>
                    <div className="text-xs text-muted-foreground">{stamp(quote?.observed_at)}</div>
                  </TableCell>
                  <TableCell className="text-right">
                    <Link href={assetHref(asset)} className="text-xs font-medium hover:underline">查看分析</Link>
                  </TableCell>
                </TableRow>
              )
            })}
          </TableBody>
        </Table></>}
        {rows.length > 0 && !valid.length && <p role="status" className="py-6 text-center text-sm text-muted-foreground">
          {error ?? "等待有效行情"} · 当前匹配币种暂无有效报价，报价更新后自动显示
        </p>}
        {!rows.length && <div role="status" className="py-6 text-center text-muted-foreground">{error ?? (loading ? "读取中…" : pool.length ? "未找到匹配资产" : "交易目录为空")}<Button variant="link" onClick={refresh}>刷新目录</Button><Button variant="link" onClick={() => setQuery("")}>清空搜索</Button></div>}
      </Panel>
    </>
  )
}
