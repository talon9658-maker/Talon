import { useState } from "react"
import { PolarAngleAxis, PolarGrid, PolarRadiusAxis, Radar, RadarChart, ResponsiveContainer } from "recharts"
import { useApi } from "@/hooks/use-api"
import { displayScore, type RadarRow } from "@/hooks/use-radar"
import { request, stamp, type Page } from "@/lib/talon"
import { LoadState, Panel } from "./desk"
import { Options } from "./filters"

interface Candle {
  open_at: number
  closed: boolean
  open: string
  high: string
  low: string
  close: string
  base_volume: string
}

export const factorLabels: Record<string, string> = {
  high_position: "高位程度", return_rank: "涨幅分位", decline_rank: "跌幅分位", volume_rank: "成交额分位",
  range_rank: "振幅分位", close_position: "收盘位置", close_drawdown: "收盘回落",
  price_position: "价格位置", large_flow: "大单流入", concentration: "集中度", oi_percentile: "持仓分位",
  positive_news: "正面新闻", large_sell: "大单卖出", depth_drop_percentile: "深度下降",
  funding_deviation: "费率偏离", negative_news: "负面新闻",
}

function measures(bar: Candle) {
  const open = Number(bar.open)
  const close = Number(bar.close)
  const high = Number(bar.high)
  const low = Number(bar.low)
  return [Math.abs(close / open - 1), Number(bar.base_volume), (high - low) / open,
    (high - Math.max(open, close)) / open, (Math.min(open, close) - low) / open, (close - low) / (high - low)]
}

async function profile(id: string, signal: AbortSignal) {
  const hour = 3600000
  const to = Math.floor(Date.now() / hour) * hour
  const from = to - 169 * hour
  const result = await request<Page<Candle>>("bars?instrument_id=" + id + "&interval=1h&from=" + from + "&to=" + to, { signal })
  const bars = result.data.filter(bar => bar.closed).sort((a, b) => a.open_at - b.open_at)
  const last = bars.pop()
  if (!last || last.open_at !== to - hour || bars.length < 24) return null
  const baseline = bars.map(measures)
  const values = measures(last)
  const axes = ["涨跌幅度", "成交量", "振幅", "上影线", "下影线", "收盘位置"].map((label, i) => {
    const sample = baseline.map(row => row[i]).filter(Number.isFinite)
    const rank = sample.filter(value => value < values[i]).length + sample.filter(value => value === values[i]).length / 2
    return { label, value: sample.length >= 24 && Number.isFinite(values[i]) ? rank * 100 / sample.length : null }
  })
  return { axes, count: bars.length, to }
}

interface MarketRadarProps {
  id: string
  row?: RadarRow
  choices: Map<string, string>
  select: (id: string) => void
}

export function MarketRadar({ id, row, choices, select }: Readonly<MarketRadarProps>) {
  const [mode, setMode] = useState("量价")
  const history = useApi(mode === "量价" ? id : null, 60000, profile)
  const result = row && displayScore(row, mode === "机会" ? "opportunity" : "risk")
  const score = result?.score
  const axes = mode === "量价" ? history.data?.axes : score?.factors?.map(factor => ({ label: factorLabels[factor.key] ?? factor.key, value: factor.score }))
  const complete = axes && axes.length >= 3 && axes.every(axis => axis.value != null)
  const note = mode === "量价" ? history.data && (stamp(history.data.to) + " 收盘 · 过去 7 天分位 · " + history.data.count + " 根")
    : result?.provisional ? "短期参考 · 低置信度 · " + row?.spot?.preview_samples + " 个历史小时样本"
    : score && "正式分 · 权重覆盖 " + (score.coverage * 100).toFixed(1) + "%"
  return <Panel title={<label>因子雷达 · <select className="bg-background" aria-label="雷达交易对" value={id} onChange={event => select(event.target.value)}>
    {Array.from(choices, ([key, symbol]) => <option key={key} value={key}>{symbol}</option>)}
  </select></label>} note={note}
    action={<Options label="雷达维度" options={["量价", "机会", "风险"]} value={mode} onChange={setMode} />}>
    <LoadState source={history} empty={!axes?.length && (mode === "量价" ? "等待最新收盘线及至少 24 个历史小时样本" : "等待 L3 监控采样")} />
    {!!axes?.length && <>
      <div className="h-64 min-w-0 sm:h-72" aria-hidden>
        <ResponsiveContainer width="100%" height="100%">
          <RadarChart data={axes} outerRadius="72%">
            <PolarGrid stroke="var(--border)" />
            <PolarAngleAxis dataKey="label" tick={{ fill: "var(--foreground)", fontSize: 11 }} />
            <PolarRadiusAxis domain={[0, 100]} tickCount={5} axisLine={false} tick={false} />
            {complete && <Radar dataKey="value" stroke="var(--primary)" strokeWidth={2} fill="var(--primary)" fillOpacity={0.14} dot isAnimationActive={false} />}
          </RadarChart>
        </ResponsiveContainer>
      </div>
      {!complete && <p className="text-xs text-muted-foreground">{mode === "量价" ? "部分小时线没有有效波动" : "正在积累样本，详见信号依据"}</p>}
      <dl className="grid grid-cols-3 gap-y-3 text-center text-xs tabular-nums">
        {axes.map(axis => <div key={axis.label}><dt className="text-muted-foreground">{axis.label}</dt>
          <dd className="mt-1 font-semibold">{axis.value == null ? "待采样" : axis.value.toFixed(1) + (mode === "量价" ? "%" : " 分")}</dd></div>)}
      </dl>
    </>}
  </Panel>
}
