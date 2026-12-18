"use client"

import Link from "next/link"
import { Search } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { stamp } from "@/lib/talon"
import { useMarket, useWorkspace } from "@/hooks/use-workspace"
import { gain, Heading, Metrics, Panel, Status } from "./desk"
import { assetHref, Change, Coin } from "./quote"

export function Markets() {
  const { query, setQuery } = useWorkspace()
  const { instruments: pool, quotes, fresh, watched, error, loading, refresh } = useMarket()
  const rows = pool.filter(({ ticker, symbol }) => (ticker + " " + symbol).toLowerCase().includes(query.toLowerCase().trim()))
  const valid = fresh ? Array.from(quotes.values()).filter((quote) => quote.quality === "OK") : []
  const rising = valid.filter((quote) => Number(quote.change_24h) > 0).length
  return (
    <>
      <Heading title="市场监控" note="现货价格、24 小时涨跌与数据质量" tag="Binance · 现货" />
      <Metrics items={[
        ["监控资产", pool.length, "个"], ["上涨", <span key="up" className={gain}>{valid.length ? rising : "—"}</span>, "/ " + valid.length],
        ["市场广度", valid.length ? (100 * rising / valid.length).toFixed(1) + "% 上涨" : "—"], ["有效报价", valid.length, "/ " + pool.length],
      ]} />
      <Panel title="现货市场" note={"已关注 " + watched.length + " 个资产"} action={
        <div className="relative w-full sm:w-56">
          <Search className="pointer-events-none absolute top-2 left-2.5 size-4 text-muted-foreground" />
          <Input type="search" value={query} onChange={(event) => setQuery(event.target.value)}
            className="pl-8" placeholder="搜索币种或交易对" aria-label="搜索币种或交易对" />
        </div>
      }>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>资产</TableHead><TableHead className="text-right">价格</TableHead>
              <TableHead className="text-right">24h 涨跌</TableHead><TableHead className="text-right">24h 成交额</TableHead>
              <TableHead className="text-center">状态</TableHead><TableHead><span className="sr-only">操作</span></TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((asset) => {
              const quote = quotes.get(asset.id)
              const ready = fresh && quote?.quality === "OK"
              return (
                <TableRow key={asset.id}>
                  <TableCell>
                    <div className="flex items-center gap-2">
                      <Coin asset={asset} />
                      <div className="font-medium">{asset.ticker} {asset.watched && "★"}<p className="text-xs text-muted-foreground">{asset.symbol}</p></div>
                    </div>
                  </TableCell>
                  <TableCell className="text-right">{quote?.last ?? "—"}</TableCell>
                  <TableCell className="text-right"><Change quote={quote} /></TableCell>
                  <TableCell className="text-right">{quote?.quote_volume ?? "—"}</TableCell>
                  <TableCell className="text-center">
                    <Status tone={ready ? "positive" : "warning"}>{ready ? "正常" : quote ? "已过期" : "暂无报价"}</Status>
                    <div className="text-xs text-muted-foreground">{stamp(quote?.observed_at)}</div>
                  </TableCell>
                  <TableCell className="text-right">
                    <Link href={assetHref(asset)} className="text-xs font-medium hover:underline">查看分析</Link>
                  </TableCell>
                </TableRow>
              )
            })}
          </TableBody>
        </Table>
        {!rows.length && <div role="status" className="py-6 text-center text-muted-foreground">{error ?? (loading ? "读取中…" : pool.length ? "未找到匹配资产" : "交易目录为空")}<Button variant="link" onClick={refresh}>刷新目录</Button><Button variant="link" onClick={() => setQuery("")}>清空搜索</Button></div>}
      </Panel>
    </>
  )
}
