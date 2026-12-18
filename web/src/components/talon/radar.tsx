"use client"

import { useState } from "react"
import Link from "next/link"
import { Button } from "@/components/ui/button"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { displayScore, useRadar, type RadarRow } from "@/hooks/use-radar"
import { stamp } from "@/lib/talon"
import { useMarket, useWorkspace } from "@/hooks/use-workspace"
import { Anomalies } from "./anomalies"
import { Episodes } from "./episodes"
import { factorLabels, MarketRadar } from "./market-radar"
import { useApi } from "@/hooks/use-api"
import type { Page } from "@/lib/talon"
import { Evidence, Heading, LoadState, Metrics, Panel, Status } from "./desk"
import { FilterSelect } from "./filters"

const rankings: Record<string, string> = { 默认排序: "", 机会优先: "opportunity", 风险优先: "risk", 资金流: "flow", 持仓变化: "oi", 异动强度: "intensity" }

type ScoreKind = "opportunity" | "risk"

function scoreText(row: RadarRow, kind: ScoreKind) {
  const { score, provisional } = displayScore(row, kind)
  if (score.value == null) return "采样中"
  return (provisional ? "参考 " : "") + score.value.toFixed(1)
}

function sortedScores(rows: RadarRow[], kind: ScoreKind) {
  return [...rows].sort((a, b) => {
    const left = displayScore(a, kind)
    const right = displayScore(b, kind)
    if (left.score.value == null || right.score.value == null) return Number(left.score.value == null) - Number(right.score.value == null)
    return Number(left.provisional) - Number(right.provisional) || right.score.value - left.score.value
  })
}

export function Radar() {
  const { radarOrder: order, setRadarOrder: setOrder } = useWorkspace()
  const [selected, setSelected] = useState("")
  const radar = useRadar()
  const view = radar.data
  const kind = rankings[order]
  const scoreKind = kind === "opportunity" || kind === "risk" ? kind : null
  const remote = kind && !scoreKind
  const ranked = useApi<Page<RadarRow>>(remote ? "radars/" + kind + "?limit=100" : null, 60000)
  const rows = scoreKind ? sortedScores(view?.data ?? [], scoreKind) : (remote ? ranked.data : view)?.data ?? []
  function coverage(key: ScoreKind) {
    if (!view) return ["加载中", ""] as const
    const results = view.data.map(row => displayScore(row, key))
    return [results.filter(item => item.score.value != null).length, "含参考 " + results.filter(item => item.provisional).length] as const
  }
  const { watched } = useMarket()
  const choices = new Map(watched.map(item => [item.id, item.symbol]))
  for (const row of [...(view?.data ?? []), ...rows]) choices.set(row.instrument_id, row.symbol + (row.market === "SPOT" ? "" : " · 永续"))
  const id = choices.has(selected) ? selected : rows[0]?.instrument_id ?? view?.data[0]?.instrument_id ?? watched[0]?.id
  const current = rows.find(item => item.instrument_id === id) ?? view?.data.find(item => item.instrument_id === id)
  return (
    <>
      <Heading title="市场雷达" note="1 小时评分 · 5 分钟资金流" tag={stamp(view?.as_of)} />
      <Metrics items={[
        ["监控标的", view?.monitored ?? "—"], ["机会覆盖", ...coverage("opportunity")],
        ["风险覆盖", ...coverage("risk")], ["资金流覆盖", view?.flow_coverage ?? "—"],
      ]} />
      <div className="grid min-w-0 gap-4 lg:grid-cols-2">
        {id && <MarketRadar key={id} id={id} row={current} choices={choices} select={setSelected} />}
        <Panel title="机会与风险" note="参考分根据近期量价计算，置信度低" action={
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
                  <TableCell className="text-right tabular-nums">{scoreText(row, "opportunity")}</TableCell>
                  <TableCell className="text-right tabular-nums">{scoreText(row, "risk")}</TableCell>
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
          <LoadState source={remote ? ranked : radar} empty={!rows.length && <Link className="underline" href="/data">{kind === "oi" ? "合约持仓数据暂不可用" : "暂无入榜数据，查看监控池"}</Link>} />
          {current && <div className="border-t pt-3 text-sm">
            <h3 className="mb-2 font-medium">信号依据 · {current.symbol}</h3>
            <RadarEvidence row={current} />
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
  const kind = mode === "机会" ? "opportunity" : "risk"
  const { score, provisional } = displayScore(row, kind)
  const spot = row.spot
  const progress: Record<string, string> = {}
  if (spot) {
    const hours = (count: number) => count + " / " + spot.minimum_hours + " 小时"
    progress.price_position = progress.high_position = spot.days + " / 30 天"
    progress.large_flow = progress.large_sell = hours(spot.flow_hours)
    progress.concentration = hours(spot.profile_hours)
    progress.depth_drop_percentile = hours(spot.depth_hours)
  }
  return <>
    <div className="flex flex-wrap items-center gap-2 text-xs tabular-nums">
      <FilterSelect label="评分因子" options={["机会", "风险"]} value={mode} onChange={setMode} />
      <strong>{scoreText(row, kind)}</strong>
      <span className="text-muted-foreground">{provisional ? "低置信度 · " + spot?.preview_samples + " 个历史小时样本" : "正式分权重覆盖 " + Math.round(score.coverage * 100) + "%"}</span>
    </div>
    {spot && score.value == null && <p className="text-xs text-muted-foreground">{spot.preview_samples < spot.preview_minimum
      ? "参考分采样 " + spot.preview_samples + " / " + spot.preview_minimum + " 小时" : "等待最新有波动的小时线收盘"}</p>}
    <div className="mt-2 grid grid-cols-3 gap-2 text-xs tabular-nums">
      {score.factors.map(factor => <div key={factor.key}>
        <div className="text-muted-foreground">{factorLabels[factor.key] ?? factor.key} · {factor.weight}%</div>
        <strong>{factor.score?.toFixed(1) ?? "待采样"}</strong>
      </div>)}
    </div>
    {spot && <details className="mt-2 text-xs" open={score.value == null}>
      <summary className="cursor-pointer">正式分采集进度</summary>
      <Evidence items={spot[kind].factors.map(factor => [factorLabels[factor.key], progress[factor.key] + (factor.score != null ? " · 已就绪" : " · 采样中")] as const)} />
    </details>}
    <Evidence items={[
      ["5 分钟净流入", row.funding_flow ?? "成交覆盖 " + row.flow_minutes + " / 5 分钟"],
      ...(!spot ? [["持仓变化", row.oi_change == null ? "合约数据暂不可用" : (row.oi_change * 100).toFixed(2) + "%"] as const] : []),
    ]} />
  </>
}
