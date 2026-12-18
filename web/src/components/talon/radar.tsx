"use client"

import { useState } from "react"
import Link from "next/link"
import { Button } from "@/components/ui/button"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { radar } from "@/data/mockData"
import { Evidence, gain, Heading, loss, Metrics, Panel, split, Status } from "./desk"
import { FilterSelect } from "./filters"

export function Radar() {
  const [order, setOrder] = useState("默认排序")
  const [selected, setSelected] = useState<(typeof radar)[number]>(radar[0])
  const rows = [...radar]
  if (order === "机会优先") rows.sort((a, b) => b.opportunity - a.opportunity)
  if (order === "风险优先") rows.sort((a, b) => b.risk - a.risk)
  return (
    <>
      <Heading title="市场雷达" note="过去 1 小时的机会与风险信号" tag="示例数据" />
      <Metrics items={[
        ["机会领先", <span key="btc" className={gain}>BTC</span>, "82"],
        ["风险领先", <span key="sol" className={loss}>SOL</span>, "79"],
        ["有效覆盖", "4", "/ 4 个资产"], ["观察窗口", "过去 1 小时"],
      ]} />
      <div className={split}>
        <Panel title="机会与风险" note="样例分数与信号因子" action={
          <FilterSelect label="排序方式" options={["默认排序", "机会优先", "风险优先"]} value={order} onChange={setOrder} />
        }>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>资产</TableHead><TableHead>倾向</TableHead>
                <TableHead className="text-right">机会</TableHead><TableHead className="text-right">风险</TableHead>
                <TableHead><span className="sr-only">信号依据</span></TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((row) => (
                <TableRow key={row.id} data-state={selected === row ? "selected" : undefined}>
                  <TableCell><Link className="font-medium hover:underline" href={"/assets/" + row.id}>{row.id.toUpperCase()}USDT</Link></TableCell>
                  <TableCell>
                    <Status tone={row.direction === "中性" ? "warning" : row.direction === "偏强" ? "positive" : "negative"}>{row.direction}</Status>
                  </TableCell>
                  <TableCell className="text-right">{row.opportunity}</TableCell>
                  <TableCell className="text-right">{row.risk}</TableCell>
                  <TableCell className="text-right">
                    <Button size="xs" variant="ghost" aria-pressed={selected === row} onClick={() => setSelected(row)}>因子</Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Panel>
        <Panel title="信号依据" note={selected.id.toUpperCase() + "USDT · 样例因子"}>
          <Evidence items={[
            ["价格位置", selected.position], ["主动成交", selected.flow],
            ["持仓变化", selected.interest + " · 1 小时"], ["新闻匹配", selected.news],
          ]} />
        </Panel>
      </div>
    </>
  )
}
