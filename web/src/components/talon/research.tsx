"use client"

import { useState } from "react"
import Link from "next/link"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { research } from "@/data/mockData"
import { Evidence, gain, Heading, loss, Metrics, Panel, split, Status } from "./desk"
import { FilterSelect } from "./filters"

export function Research() {
  const [filter, setFilter] = useState("全部信号")
  const rows = research.filter((row) => filter === "全部信号" || row.kind === filter)
  return (
    <>
      <Heading title="研究中心" note="样例信号在不同观察期限的变化" tag="静态复盘样例" />
      <Metrics items={[["观察信号", 12, "条"], ["已到期", 8, "条"], ["未到期", 3, "条"], ["数据不完整", 1, "条"]]} />
      <div className={split}>
        <Panel title="信号追踪" note="近期信号样例" action={
          <FilterSelect label="筛选信号" options={["全部信号", "机会信号", "风险信号"]} value={filter} onChange={setFilter} />
        }>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>资产</TableHead><TableHead>信号</TableHead><TableHead>期限</TableHead>
                <TableHead className="text-right">区间变化</TableHead><TableHead>状态</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((row) => (
                <TableRow key={row.id} id={row.id} className="scroll-mt-20 target:bg-muted">
                  <TableCell><Link href={"/assets/" + row.id} className="hover:underline">{row.id.toUpperCase()}USDT</Link></TableCell>
                  <TableCell>{row.name}</TableCell><TableCell>{row.period}</TableCell>
                  <TableCell className="text-right">{row.change ? <span className={row.change.startsWith("+") ? gain : loss}>{row.change}</span> : "—"}</TableCell>
                  <TableCell><Status tone={row.change ? "positive" : "warning"}>{row.status}</Status></TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Panel>
        <Panel title="读数说明" note="区间变化仅包含信号触发后的价格变化，未计入费用、滑点或对照基准。">
          <Evidence items={[["未到期", "排除在已完成样本外"], ["缺失数据", "单独标注为 —"]]} />
        </Panel>
      </div>
    </>
  )
}
