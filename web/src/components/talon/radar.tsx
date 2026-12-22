"use client"

import { useState } from "react"
import { Sampling } from "./sampling"
import Link from "next/link"
import { useRouter } from "next/navigation"
import { CartesianGrid, Line, LineChart, ReferenceLine, ResponsiveContainer, Scatter, ScatterChart, Tooltip, XAxis, YAxis, ZAxis } from "recharts"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { Change, assetHref, formatPrice } from "./quote"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { displayScore, useRadar, type RadarRow } from "@/hooks/use-radar"
import { stamp } from "@/lib/talon"
import { useMarket, useWorkspace } from "@/hooks/use-workspace"
import { Anomalies, type Anomaly } from "./anomalies"
import { factorLabels, MarketRadar, median } from "./market-radar"
import { useApi } from "@/hooks/use-api"
import type { Page } from "@/lib/talon"
import { Evidence, Heading, LoadState, Metrics, Panel } from "./desk"
import { FilterSelect, Options, useListPage } from "./filters"

const rankings = ["默认排序", "机会优先", "风险优先", "资金流", "异动强度", "成交额放大", "持仓变化"]
const compact = new Intl.NumberFormat("zh-CN", { notation: "compact", maximumFractionDigits: 2 })

export function Radar() {
  const router = useRouter()
  const { radarOrder: order, setRadarOrder: setOrder, selected } = useWorkspace()
  const { instruments, quotes, error } = useMarket()
  const { quadrant, setQuadrant, scope, setScope, model, setModel, selectedIds, setSelectedIds,
    query, setQuery, radarPage, setRadarPage } = useWorkspace().radarFilters
  const radar = useRadar()
  const events = useApi<Page<Anomaly>>("anomalies", 30000)
  const rows = new Map(radar.data?.data.filter(row => row.market === "SPOT").map(row => [row.instrument_id, row]))
  const recent = new Map<string, number>()
  const cutoff = (events.data?.as_of ?? radar.data?.as_of ?? 0) - 86400000
  for (const event of events.data?.data ?? []) {
    if (event.phase !== "triggered" || event.observed_at < cutoff) continue
    const ratio = event.kind === "volume_spike" ? event.value : 0
    recent.set(event.instrument_id, Math.max(ratio, recent.get(event.instrument_id) ?? 0))
  }
  const preview = model === "参考分"
  const assets = instruments.filter(asset => {
    if (scope === "监控池") return rows.has(asset.id)
    return scope === "自选" ? asset.watched : asset.status === "TRADING"
  })
  const initial = [selected, ...assets.filter(asset => asset.watched).map(asset => asset.id), ...assets.map(asset => asset.id)]
  const choices = new Map(assets.map(asset => [asset.id, asset]))
  const comparison = selectedIds?.filter(id => choices.has(id)) ?? [...new Set(initial)].filter(id => choices.has(id)).slice(0, 6)
  function toggle(id: string) {
    setSelectedIds(comparison.includes(id) ? comparison.filter(key => key !== id) : [...comparison, id])
  }
  const entries = assets.map(asset => {
    const row = rows.get(asset.id)
    const quote = quotes.get(asset.id)
    const spot = row?.spot
    const opportunity = preview ? spot?.preview_opportunity : spot?.opportunity
    const risk = preview ? spot?.preview_risk : spot?.risk
    const strongest = [...(opportunity?.factors ?? []), ...(risk?.factors ?? [])]
      .filter(f => f.score != null).sort((a,b) => Number(b.score) - Number(a.score))[0]
    const reason = strongest ? factorLabels[strongest.key] + " " + strongest.score?.toFixed(1) : "待采样"
    const flow = row?.funding_flow == null ? null : Number(row.funding_flow)
    const spike = recent.get(asset.id) || null
    const metrics: Record<string, number | undefined | null> = {
      机会优先: opportunity?.value, 风险优先: risk?.value, 资金流: flow, 异动强度: row?.intensity?.value,
      成交额放大: spike, 持仓变化: row?.oi_change,
    }
    return {asset, quote, flow, reason, metrics, volume: Number(quote?.quote_volume ?? 0), opportunity: opportunity?.value, risk: risk?.value}
  })

  const points = entries.filter(item => item.opportunity != null && item.risk != null)
  const risks = entries.flatMap(item => item.risk == null ? [] : [item.risk])
  const flows = entries.flatMap(item => item.flow == null ? [] : [item.flow])
  const monitored = entries.filter(item => rows.has(item.asset.id)).length
  const riskMid = median(points.map(item => Number(item.risk)))
  const opportunityMid = median(points.map(item => Number(item.opportunity)))
  const regions = ["高机会低风险", "高机会高风险", "低机会低风险", "低机会高风险"]
  function region(item: typeof entries[number]) {
    if (item.opportunity == null || item.risk == null) return ""
    return regions[(item.opportunity >= opportunityMid ? 0 : 2) + (item.risk >= riskMid ? 1 : 0)]
  }
  const field = order === "风险优先" ? "risk" : "opportunity"
  const previousField = preview ? field === "risk" ? "preview_risk" : "preview_opportunity" : field
  const ordered = entries.filter(item => order === "默认排序" || item.metrics[order] != null)
  if (order !== "默认排序") ordered.sort((a,b) => Number(b.metrics[order]) - Number(a.metrics[order]))
  const comparable = ordered.flatMap(item => {
    const previous = rows.get(item.asset.id)?.previous?.[previousField]
    const current = item[field]
    return previous != null && current != null ? [{id: item.asset.id, previous, current}] : []
  })
  const ranks = new Map(comparable.map(item => {
    const rank = 1 + comparable.filter(other => other.current > item.current).length
    const before = 1 + comparable.filter(other => other.previous > item.previous).length
    return [item.id, {rank, delta: before - rank}]
  }))
  const showRank = ["默认排序", "机会优先", "风险优先"].includes(order)
  const ranked = ordered.filter(item => item.asset.symbol.includes(query.trim().toUpperCase()) && (quadrant === "全部" || region(item) === quadrant))
  const page = useListPage("现货排行", ranked, JSON.stringify([scope, model, order, quadrant, query]), radarPage, setRadarPage)
  const profiles = Array.from(rows.values()).flatMap(row => row.spot?.profile?.every(value => value != null) ? [row.spot.profile as number[]] : [])
  const live = entries.filter(item => item.quote?.quality === "OK")
  const up = live.filter(item => Number(item.quote?.change_24h) > 0).length
  const extra = ["异动强度", "成交额放大", "持仓变化"].includes(order)
  return <>
    <Heading title="市场雷达" note={"现货 · " + stamp(radar.data?.as_of)} action={
      <Options label="雷达范围" options={["自选", "监控池", "全市场"]} value={scope} onChange={value => {
        setScope(value)
        setQuadrant("全部")
        setSelectedIds(undefined)
        setQuery("")
      }} />
    } />
    <LoadState source={radar} />
    {error && <p role="status">{error}</p>}
    <Metrics items={[
      ["24h 上涨占比", live.length ? (up / live.length * 100).toFixed(1) + "%" : "待更新", up + " / " + live.length],
      ["近期异动标的", events.data ? entries.filter(item => recent.has(item.asset.id)).length : "—", "近 100 条 · 24h 内"],
      ["5 分钟净流入标的", flows.length ? flows.filter(value => value > 0).length : "—", "覆盖 " + flows.length + " / " + entries.length],
      ["风险分 ≥ 70", risks.length ? risks.filter(value => value >= 70).length : "—", risks.length ? model + " · 覆盖 " + risks.length + " / " + entries.length : "暂无评分"],
    ]} />
    <div className="grid min-w-0 gap-4 lg:grid-cols-2">
      <Panel title="机会与风险" note={"雷达数据覆盖 " + monitored + " / " + entries.length + " · 双分齐全 " + points.length + " · 气泡大小为 24h 成交额"} action={
        <Options label="评分模型" options={["参考分", "正式分"]} value={model} onChange={value => { setModel(value); setQuadrant("全部") }} />
      }>
        <div className="flex min-h-72 flex-col justify-center gap-2 text-xs text-muted-foreground">
          <p>{preview ? "短期量价 · 低置信度" : "现货正式分 · 成交与盘口"}</p>
          {!points.length ? <p className="m-auto">{preview ? "等待小时线样本" : "正式分仍在积累成交和盘口样本"}</p> :
            <ResponsiveContainer width="100%" height={270}>
              <ScatterChart margin={{top:32, right:24, bottom:18, left:0}}>
                <CartesianGrid strokeDasharray="3 4" stroke="var(--border)" />
                <XAxis type="number" dataKey="risk" domain={[0,100]} name="风险" label={{value:"风险分", position:"insideBottom", offset:-10}} />
                <YAxis type="number" dataKey="opportunity" domain={[0,100]} width={46} name="机会" label={{value:"机会分", position:"top", offset:14}} />
                <ZAxis dataKey="volume" range={[60,530]} name="成交额" />
                <ReferenceLine x={riskMid} stroke="var(--muted-foreground)" /><ReferenceLine y={opportunityMid} stroke="var(--muted-foreground)" />
                <Tooltip content={({payload}) => {
                  const item: typeof entries[number] | undefined = payload?.[0]?.payload
                  return item && <div className="rounded-md border bg-popover p-3 text-popover-foreground">
                    <strong>{item.asset.symbol} · {formatPrice(item.quote?.last, item.asset.tick)}</strong>
                    <p>机会 {item.opportunity?.toFixed(1)} · 风险 {item.risk?.toFixed(1)}</p>
                    <p>{region(item)}</p>
                    <p>{item.reason} · 成交额 {compact.format(item.volume)}</p>
                  </div>
                }} />
                <Scatter data={points.filter(item => quadrant === "全部" || region(item) === quadrant)} fill="var(--primary)" fillOpacity={0.6} className="cursor-pointer" isAnimationActive={false}
                  onClick={point => router.push(assetHref(point.payload.asset))} />
              </ScatterChart>
            </ResponsiveContainer>}
          {points.length > 0 && <p>中位数 · 机会 {opportunityMid.toFixed(1)} / 风险 {riskMid.toFixed(1)}</p>}
          <Options label="象限筛选" options={["全部", ...regions]} value={quadrant} onChange={setQuadrant} />
        </div>
      </Panel>
      <MarketRadar profiles={profiles} assets={comparison.map(id => choices.get(id)!)} toggle={toggle} />
    </div>
    <Panel title="现货排行" note={model + " · " + ranked.length + " 个标的"} action={<div className="flex flex-wrap gap-2">
      <Input className="h-8 w-32" aria-label="搜索交易对" placeholder="搜索交易对" value={query} onChange={e => setQuery(e.target.value)} />
      <FilterSelect label="排序方式" options={rankings} value={order} onChange={setOrder} />
    </div>}>
      {showRank && <p className="text-xs text-muted-foreground">{field === "risk" ? "风险" : "机会"}排名 · 较上小时 · {comparable.length} 个共同样本</p>}
      <div key={page.index} className="overflow-auto"><Table className="min-w-[960px] table-fixed tabular-nums">
        <TableHeader><TableRow>
          <TableHead className="w-14">对比</TableHead><TableHead className="w-36">交易对</TableHead>
          {showRank && <TableHead className="w-24">名次 / 升降</TableHead>}
          {["最新价", "24h 涨跌", "机会", "风险", "5m 净流入", ...(extra ? [order] : [])].map(label => <TableHead key={label} className="text-right">{label}</TableHead>)}
          <TableHead className="w-40 text-right">突出因子</TableHead>
          <TableHead className="w-28 text-right">采集状态</TableHead>
        </TableRow></TableHeader>
        <TableBody>{page.rows.map(item => <TableRow key={item.asset.id}>
          <TableCell><Checkbox aria-label={"对比 " + item.asset.symbol} checked={comparison.includes(item.asset.id)} onCheckedChange={() => toggle(item.asset.id)} /></TableCell>
          <TableCell className="truncate"><Link className="font-medium hover:underline" href={assetHref(item.asset)}>{item.asset.symbol}</Link></TableCell>
          {showRank && <TableCell>{rankText(ranks.get(item.asset.id))}</TableCell>}
          <TableCell className="truncate text-right" title={item.quote?.last}>{formatPrice(item.quote?.last, item.asset.tick)}</TableCell>
          <TableCell className="text-right"><Change quote={item.quote} /></TableCell>
          {(["opportunity", "risk"] as const).map(key => {
            const value = item[key]
            return <TableCell key={key} className="text-right" title={value?.toString()}>
              {value?.toFixed(1) ?? "—"}
              <div className="mt-1 h-1 overflow-hidden rounded bg-muted">
                {value != null && <div className={key === "risk" ? "h-full bg-rose-500" : "h-full bg-emerald-500"} style={{width: value + "%"}} />}
              </div>
            </TableCell>
          })}
          <TableCell className="text-right">{item.flow == null ? "—" : compact.format(item.flow)}</TableCell>
          {extra && <TableCell className="text-right">{order === "持仓变化" ? (100 * Number(item.metrics[order])).toFixed(2) + "%" : item.metrics[order]?.toFixed(2) + (order === "成交额放大" ? " 倍" : "")}</TableCell>}
          <TableCell className="text-right text-muted-foreground">{item.reason}</TableCell>
          <TableCell className="text-right"><Link className="underline underline-offset-4" href={"/data?symbol=" + encodeURIComponent(item.asset.symbol) + "#pool"}>
            {!rows.has(item.asset.id) ? "申请监控" : item.risk == null || item.opportunity == null ? "查看缺项" : "查看采集"}
          </Link></TableCell>
        </TableRow>)}</TableBody>
      </Table></div>
      {page.controls}
      {!ranked.length && <p className="text-sm text-muted-foreground">{order === "持仓变化" ? "合约持仓数据暂不可用" : "当前范围暂无符合条件的标的"}</p>}
    </Panel>
    <Anomalies events={events.data?.data ?? []} error={events.error} />
  </>
}

function rankText(item?: { rank: number, delta: number }) {
  if (!item) return "待对比"
  const change = item.delta > 0 ? "↑" + item.delta : item.delta < 0 ? "↓" + -item.delta : "持平"
  return item.rank + " · " + change
}

function scoreText(row: RadarRow, kind: "opportunity" | "risk") {
  const { score, provisional } = displayScore(row, kind)
  if (score.value == null) return "采样中"
  return (provisional ? "参考 " : "") + score.value.toFixed(1)
}

interface HistoryPoint {
  hour: number
  sampled_at: number
  opportunity: number | null
  risk: number | null
  preview_opportunity: number | null
  preview_risk: number | null
}

export function RadarEvidence({ row }: Readonly<{ row: RadarRow }>) {
  const [mode, setMode] = useState("机会")
  const kind = mode === "机会" ? "opportunity" : "risk"
  const { score, provisional } = displayScore(row, kind)
  const spot = row.spot
  const history = useApi<Page<HistoryPoint>>(spot ? "radar/history?instrument_id=" + row.instrument_id : null, 300000)
  const series = history.data?.data.flatMap((item, index, items) => {
    const key = provisional ? (kind === "opportunity" ? "preview_opportunity" : "preview_risk") : kind
    const point = { hour:item.hour, value:item[key] }
    const previous = items[index-1]
    return previous && item.hour - previous.hour > 3600000 ? [{hour: previous.hour + 3600000, value:null}, point] : [point]
  }) ?? []
  const count = series.filter(item => item.value != null).length
  const currentHour = Math.floor((history.data?.as_of ?? 0) / 3600000) * 3600000
  const prior = series.flatMap(point => point.hour < currentHour && point.value != null ? [point.value] : [])
  const current = score.value
  const percentile = current != null && prior.length >= 24
    ? prior.reduce((sum, value) => sum + (value < current ? 1 : value === current ? .5 : 0), 0) / prior.length * 100 : null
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
        <strong title={factor.score?.toString()}>{factor.score?.toFixed(1) ?? "待采样"}</strong>
        <div className="mt-1 h-1 rounded bg-muted">
          {factor.score != null && <div className="h-full rounded bg-primary" style={{width: factor.score + "%"}} />}
        </div>
      </div>)}
    </div>
    {spot && <div className="min-w-0 text-xs">
      <div className="flex justify-between text-muted-foreground"><span>{mode}{provisional ? "参考分" : "正式分"}趋势 · 近 30 天</span><span>{count} 个小时样本</span></div>
      {current != null && <p className="my-2 tabular-nums">{percentile == null
        ? "历史分位采样 " + prior.length + " / 24 小时" : "近 30 天第 " + percentile.toFixed(1) + " 百分位 · " + prior.length + " 个历史小时"}</p>}
      <LoadState source={history} empty={count < 2 && "等待累积两个小时样本"} />
      {count >= 2 && <ResponsiveContainer width="100%" height={100}>
        <LineChart data={series} margin={{top: 6, right: 8, left: 6}}>
          <XAxis type="number" dataKey="hour" domain={["dataMin", "dataMax"]} tickFormatter={value => stamp(value).slice(5,-3)} minTickGap={26} fontSize={10} />
          <YAxis domain={[0,100]} hide />
          <Tooltip labelFormatter={value => stamp(Number(value))} contentStyle={{background:"var(--popover)"}} />
          <Line dataKey="value" name={mode + "分"} stroke="var(--primary)" dot={count < 10} isAnimationActive={false} />
        </LineChart>
      </ResponsiveContainer>}
    </div>}
    {spot && <details className="mt-2 text-xs" open={score.value == null}>
      <summary className="cursor-pointer">正式分采集进度</summary>
      <p className="mt-2 text-muted-foreground">正式分有效权重覆盖 {Math.round(spot[kind].coverage * 100)}% · 历史样本达到门槛且当前因子可用后计入覆盖</p>
      <Sampling spot={spot} />
      <Evidence items={spot[kind].factors.map(factor => [factorLabels[factor.key], progress[factor.key] + (factor.score != null ? " · 已就绪" : " · 采样中")] as const)} />
    </details>}
    <Evidence items={[
      ["5 分钟净流入", row.funding_flow == null ? "成交覆盖 " + row.flow_minutes + " / 5 分钟" : Number(row.funding_flow).toLocaleString("zh-CN", { maximumFractionDigits: 2 }) + " USDT"],
      ...(!spot ? [["持仓变化", row.oi_change == null ? "合约数据暂不可用" : (row.oi_change * 100).toFixed(2) + "%"] as const] : []),
    ]} />
  </>
}
