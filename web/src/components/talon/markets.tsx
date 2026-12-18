"use client"

import Link from "next/link"
import { Search } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { assets, radar } from "@/data/mockData"
import { useWorkspace } from "@/hooks/use-workspace"
import { gain, Heading, Metrics, Panel, Status } from "./desk"
import { Change, Coin } from "./quote"

export function Markets() {
  const { query, setQuery, watchlist, select } = useWorkspace()
  const pool = assets.filter(({ id }) => radar.some((item) => item.id === id) || watchlist.includes(id))
  const rows = pool.filter(({ name, symbol }) => (name + " " + symbol).toLowerCase().includes(query.toLowerCase().trim()))
  const rising = pool.filter((asset) => asset.rising).length
  return (
    <>
      <Heading title="市场监控" note="现货价格、24 小时涨跌与数据质量" tag="静态样例 · 现货" />
      <Metrics items={[
        ["监控资产", pool.length, "个"], ["上涨", <span key="up" className={gain}>{rising}</span>, "/ " + pool.length],
        ["市场广度", rising > pool.length / 2 ? "偏强" : "中性"], ["数据时间", "12:40", "示意"],
      ]} />
      <Panel title="关注市场" note={"已关注 " + watchlist.length + " 个资产"} action={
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
              <TableHead className="text-right">24h 涨跌</TableHead><TableHead className="text-right">成交额倍数</TableHead>
              <TableHead className="text-center">状态</TableHead><TableHead><span className="sr-only">操作</span></TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((asset) => {
              const factor = radar.find((item) => item.id === asset.id)
              return (
                <TableRow key={asset.id}>
                  <TableCell>
                    <div className="flex items-center gap-2">
                      <Coin asset={asset} />
                      <div className="font-medium">{asset.name}<p className="text-xs text-muted-foreground">{asset.symbol}</p></div>
                    </div>
                  </TableCell>
                  <TableCell className="text-right">{asset.price}</TableCell>
                  <TableCell className="text-right"><Change asset={asset} /></TableCell>
                  <TableCell className="text-right">{factor?.multiple ?? "—"}</TableCell>
                  <TableCell className="text-center">
                    <Status tone={factor?.quality === "数据可用" ? "positive" : "warning"}>{factor?.quality ?? "缺少因子"}</Status>
                  </TableCell>
                  <TableCell className="text-right">
                    <Link href={"/assets/" + asset.id} onClick={() => select(asset.id)} className="text-xs font-medium hover:underline">查看分析</Link>
                  </TableCell>
                </TableRow>
              )
            })}
          </TableBody>
        </Table>
        {!rows.length && <div role="status" className="py-6 text-center text-muted-foreground">未找到匹配资产<Button variant="link" onClick={() => setQuery("")}>清空搜索</Button></div>}
      </Panel>
    </>
  )
}
