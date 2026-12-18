"use client"

import { useState } from "react"
import Link from "next/link"
import { Button } from "@/components/ui/button"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { useRadar, type RadarRow } from "@/hooks/use-radar"
import { stamp } from "@/lib/talon"
import { useMarket, useWorkspace } from "@/hooks/use-workspace"
import { Anomalies } from "./anomalies"
import { Episodes } from "./episodes"
import { MarketRadar } from "./market-radar"
import { useApi } from "@/hooks/use-api"
import type { Page } from "@/lib/talon"
import { Evidence, Heading, LoadState, Metrics, Panel, Status } from "./desk"
import { FilterSelect } from "./filters"

const rankings: Record<string, string> = { 默认排序: "", 机会优先: "opportunity", 风险优先: "risk", 资金流: "flow", 持仓变化: "oi", 异动强度: "intensity" }

export function Radar() {
  const { radarOrder: order, setRadarOrder: setOrder } = useWorkspace()
  const [selected, setSelected] = useState("")
  const radar = useRadar()
  const view = radar.data
  const kind = rankings[order]
  const ranked = useApi<Page<RadarRow>>(kind ? "radars/" + kind + "?limit=100" : null, 60000)
  const rows = (kind ? ranked.data : view)?.data ?? []
  const { watched } = useMarket()
  const choices = new Map(watched.map(item => [item.id, item.symbol]))
  for (const row of [...(view?.data ?? []), ...rows]) choices.set(row.instrument_id, row.symbol + (row.market === "SPOT" ? "" : " · 永续"))
  const id = choices.has(selected) ? selected : rows[0]?.instrument_id ?? view?.data[0]?.instrument_id ?? watched[0]?.id
  const current = rows.find(item => item.instrument_id === id) ?? view?.data.find(item => item.instrument_id === id)
  return (
    <>
      <Heading title="市场雷达" note="1 小时评分 · 5 分钟资金流与持仓变化" tag={stamp(view?.as_of)} />
      <Metrics items={[
        ["监控标的", view?.monitored ?? "—"], ["机会覆盖", view?.opportunity_coverage ?? "—"],
        ["风险覆盖", view?.risk_coverage ?? "—"], ["资金流覆盖", view?.flow_coverage ?? "—"],
      ]} />
      <div className="grid min-w-0 gap-4 lg:grid-cols-2">
        {id && <MarketRadar key={id} id={id} row={current} choices={choices} select={setSelected} />}
        <Panel title="机会与风险" note="按监控池采样" action={
          <FilterSelect label="排序方式" options={Object.keys(rankings)} value={order} onChange={value => { setOrder(value); setSelected("") }} />
        }>
          <div className="max-h-96 overflow-auto"><Table>
            <TableHeader>
              <TableRow>
                <TableHead>资产</TableHead><TableHead>市场</TableHead>
                <TableHead className="text-right">机会</TableHead><TableHead className="text-right">风险</TableHead>
                {["flow", "oi", "intensity"].includes(kind) && <TableHead>{order}</TableHead>}
                <TableHead><span className="sr-only">信号依据</span></TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((row) => (
                <TableRow key={row.instrument_id} data-state={current === row ? "selected" : undefined}>
                  <TableCell><button className="font-medium hover:underline" onClick={() => setSelected(row.instrument_id)}>{row.symbol}</button></TableCell>
                  <TableCell>
                    <Status>{row.market === "SPOT" ? "现货" : "永续"}</Status>
                  </TableCell>
                  <TableCell className="text-right">{row.opportunity.value?.toFixed(1) ?? "—"}</TableCell>
                  <TableCell className="text-right">{row.risk.value?.toFixed(1) ?? "—"}</TableCell>
                  {kind === "flow" && <TableCell>{row.funding_flow ?? "—"}</TableCell>}
                  {kind === "oi" && <TableCell>{row.oi_change == null ? "—" : (row.oi_change * 100).toFixed(2) + "%"}</TableCell>}
                  {kind === "intensity" && <TableCell>{row.intensity?.value?.toFixed(1) ?? "—"}</TableCell>}
                  <TableCell className="text-right">
                    {row.market === "SPOT" && <Button size="xs" variant="ghost" nativeButton={false} render={<Link href={"/assets?instrument=" + row.instrument_id} />}>分析</Button>}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table></div>
          <LoadState source={kind ? ranked : radar} empty={!rows.length && <Link className="underline" href="/data">暂无入榜数据，查看监控池</Link>} />
          {current && <div className="border-t pt-3 text-sm">
            <h3 className="mb-2 font-medium">信号依据 · {current.symbol}</h3>
            <div className="max-h-56 overflow-auto"><RadarEvidence row={current} /></div>
          </div>}
        </Panel>
      </div>
      <Episodes />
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
