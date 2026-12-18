"use client"

import { useState } from "react"
import Link from "next/link"
import { Button } from "@/components/ui/button"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { useRadar, type RadarRow } from "@/hooks/use-radar"
import { stamp } from "@/lib/talon"
import { useWorkspace } from "@/hooks/use-workspace"
import { Anomalies } from "./anomalies"
import { Evidence, Heading, LoadState, Metrics, Panel, split, Status } from "./desk"
import { FilterSelect } from "./filters"

export function Radar() {
  const { radarOrder: order, setRadarOrder: setOrder } = useWorkspace()
  const [selected, setSelected] = useState("")
  const radar = useRadar()
  const view = radar.data
  const rows = [...(view?.data ?? [])]
  const metric = order === "风险优先" ? "risk" : "opportunity"
  if (order !== "默认排序") rows.sort((a, b) => (b[metric].value ?? -1) - (a[metric].value ?? -1))
  const current = rows.find((item) => item.instrument_id === selected) ?? rows[0]
  return (
    <>
      <Heading title="市场雷达" note="1 小时评分 · 5 分钟资金流与持仓变化" tag={stamp(view?.as_of)} />
      <Metrics items={[
        ["监控标的", view?.monitored ?? "—"], ["机会覆盖", view?.opportunity_coverage ?? "—"],
        ["风险覆盖", view?.risk_coverage ?? "—"], ["资金流覆盖", view?.flow_coverage ?? "—"],
      ]} />
      <div className={split}>
        <Panel title="机会与风险" note="按监控池采样" action={
          <FilterSelect label="排序方式" options={["默认排序", "机会优先", "风险优先"]} value={order} onChange={setOrder} />
        }>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>资产</TableHead><TableHead>市场</TableHead>
                <TableHead className="text-right">机会</TableHead><TableHead className="text-right">风险</TableHead>
                <TableHead><span className="sr-only">信号依据</span></TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((row) => (
                <TableRow key={row.instrument_id} data-state={current === row ? "selected" : undefined}>
                  <TableCell>{row.market === "SPOT" ? <Link className="font-medium hover:underline" href={"/assets?instrument=" + row.instrument_id}>{row.symbol}</Link> : row.symbol}</TableCell>
                  <TableCell>
                    <Status>{row.market === "SPOT" ? "现货" : "永续"}</Status>
                  </TableCell>
                  <TableCell className="text-right">{row.opportunity.value?.toFixed(1) ?? "—"}</TableCell>
                  <TableCell className="text-right">{row.risk.value?.toFixed(1) ?? "—"}</TableCell>
                  <TableCell className="text-right">
                    <Button size="xs" variant="ghost" aria-pressed={current === row} onClick={() => setSelected(row.instrument_id)}>因子</Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
          <LoadState source={radar} empty={!rows.length && <Link className="underline" href="/data">暂无雷达数据，查看监控池</Link>} />
        </Panel>
        <Panel title="信号依据" note={current?.symbol}>
          {current ? <RadarEvidence row={current} /> : "暂无因子"}
        </Panel>
      </div>
      <Anomalies />
    </>
  )
}

export function RadarEvidence({ row }: Readonly<{ row: RadarRow }>) {
  const [mode, setMode] = useState("机会")
  const score = mode === "机会" ? row.opportunity : row.risk
  return <>
    <FilterSelect label="评分因子" options={["机会", "风险"]} value={mode} onChange={setMode} />
    <Evidence items={[
      [mode + "分", score.value?.toFixed(1) ?? "数据不足"], ["权重覆盖", (100 * score.coverage).toFixed(1) + "%"],
      ...(score.factors ?? []).map((factor) => [factor.key, (factor.score?.toFixed(1) ?? "缺失") + " · 权重 " + factor.weight] as const),
      ["资金净流入", row.funding_flow ?? "—"], ["持仓变化", row.oi_change == null ? "—" : (row.oi_change * 100).toFixed(2) + "%"],
      ["新闻影响", row.news_impact_state],
    ]} />
  </>
}
