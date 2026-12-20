import type { Instrument } from "@/hooks/use-market"
import { PolarAngleAxis, PolarGrid, PolarRadiusAxis, Radar, RadarChart, ResponsiveContainer } from "recharts"
import { useApi } from "@/hooks/use-api"
import { ChartTooltip } from "@/components/ui/chart"
import { request, stamp, type Page } from "@/lib/talon"
import { LoadState, Panel } from "./desk"
import { X } from "lucide-react"
import { useListPage } from "./filters"

interface Candle {
  open_at: number
  closed: boolean
  open: string
  high: string
  low: string
  close: string
  quote_volume: string
}

export const factorLabels: Record<string, string> = {
  high_position: "高位程度", return_rank: "涨幅分位", decline_rank: "跌幅分位", volume_rank: "成交额分位",
  range_rank: "振幅分位", close_position: "收盘位置", close_drawdown: "收盘回落",
  price_position: "价格位置", large_flow: "大单流入", concentration: "集中度", oi_percentile: "持仓分位",
  positive_news: "正面新闻", large_sell: "大单卖出", depth_drop_percentile: "深度下降",
  funding_deviation: "费率偏离", negative_news: "负面新闻",
}

export function median(values: number[]) {
  if (!values.length) return 0
  const sorted = [...values].sort((a, b) => a - b)
  const mid = Math.floor(sorted.length / 2)
  return sorted.length % 2 ? sorted[mid] : (sorted[mid - 1] + sorted[mid]) / 2
}

function measures(bar: Candle) {
  const open = Number(bar.open)
  const close = Number(bar.close)
  const high = Number(bar.high)
  const low = Number(bar.low)
  return [close / open - 1, Number(bar.quote_volume), (high - low) / open,
    (high - Math.max(open, close)) / open, (Math.min(open, close) - low) / open, (close - low) / (high - low)]
}

async function profile(id: string, to: number, signal: AbortSignal) {
  const hour = 3600000
  const from = to - 168 * hour
  const result = await request<Page<Candle>>("bars?instrument_id=" + id + "&interval=1h&from=" + from + "&to=" + to, { signal })
  const bars = result.data.filter(bar => bar.closed).sort((a, b) => a.open_at - b.open_at)
  const last = bars.pop()
  if (!last || last.open_at !== to - hour || bars.length < 24) return null
  const baseline = bars.map(measures)
  const values = measures(last)
  const axes = ["价格动量", "成交活跃度", "波动强度", "上影线", "下影线", "收盘位置"].map((label, i) => {
    const sample = baseline.map(row => row[i]).filter(Number.isFinite)
    const rank = sample.filter(value => value < values[i]).length + sample.filter(value => value === values[i]).length / 2
    const raw = i === 1 ? values[i].toLocaleString() + " USDT" : (values[i] * 100).toFixed(2) + "%"
    return { label, raw, value: sample.length >= 24 && Number.isFinite(values[i]) ? rank * 100 / sample.length : null }
  })
  return { axes, count: bars.length, to }
}

const colors = ["var(--foreground)", "#059669", "#e11d48", "#2563eb", "#d97706", "#9333ea", "#0891b2", "#db2777", "#65a30d", "#78716c"]

async function compare(key: string, signal: AbortSignal) {
  const to = Math.floor(Date.now() / 3600000) * 3600000
  const profiles = await Promise.allSettled(key.split(",").map(id => profile(id, to, signal)))
  const series = profiles.map(result => result.status === "fulfilled" ? result.value : null)
  const axes = series.find(item => item)?.axes.map(({ label }, i) => ({
    label, ...Object.fromEntries(series.map((item, index) => ["series" + index, item?.axes[i].value])),
  }))
  return { to, series, axes }
}

export function MarketRadar({ assets: selected, toggle, profiles }: Readonly<{ profiles: number[][], assets: Instrument[], toggle: (id: string) => void }>) {
  const page = useListPage("量价对比", selected)
  const assets = page.rows
  const history = useApi(assets.map(asset => asset.id).join(",") || null, 60000, compare)
  const data = history.data
  const axes = data?.axes?.map((axis, i) => ({ ...axis, baseline: median(profiles.map(values => values[i])) }))
  return <Panel title="量价对比" note={data && stamp(data.to) + " 收盘 · 近 7 天分位"} action={<span className="text-xs tabular-nums">已选 {selected.length} 个</span>}>
    {page.controls}
    <div className="flex flex-wrap gap-3 text-xs">
      {profiles.length > 1 && <span>虚线 · 监控池中位数（{profiles.length}）</span>}
      {assets.map((asset, index) => <button key={asset.id} className="flex items-center gap-1 hover:underline" onClick={() => toggle(asset.id)} aria-label={"移除对比 " + asset.ticker}>
        <span className="h-0.5 w-4" style={{backgroundColor: colors[index]}} />{asset.ticker}
        {data && !data.series[index]?.axes.every(axis => axis.value != null) && " · 样本不足"}<X className="size-3" />
      </button>)}
    </div>
    <LoadState source={history} empty={!data?.axes && (assets.length ? "等待最新收盘线和至少 24 个历史小时样本" : "暂无对比标的")} />
    {data?.axes && <div className="h-64 min-w-0">
      <ResponsiveContainer width="100%" height="100%">
        <RadarChart data={axes} outerRadius="64%">
          <PolarGrid stroke="var(--border)" />
          <PolarAngleAxis dataKey="label" tick={{ fill: "var(--foreground)", fontSize: 11 }} />
          <PolarRadiusAxis domain={[0, 100]} tickCount={5} axisLine={false} tick={false} />
          <ChartTooltip formatter={(value, name, item) => {
            const index = assets.findIndex(asset => asset.ticker === name)
            const raw = data.series[index]?.axes.find(axis => axis.label === item.payload.label)?.raw
            return Number(value).toFixed(1) + "%" + (raw ? " · 原值 " + raw : "")
          }} contentStyle={{background:"var(--popover)",borderColor:"var(--border)"}} />
          {profiles.length > 1 && <Radar name="监控池中位数" dataKey="baseline" stroke="var(--muted-foreground)" strokeDasharray="4 4" fill="none" isAnimationActive={false} />}
          {assets.map((asset, index) => data.series[index]?.axes.every(axis => axis.value != null) &&
            <Radar key={asset.id} name={asset.ticker} dataKey={"series" + index} stroke={colors[index]} strokeWidth={2} fill={colors[index]} fillOpacity={0.08} dot isAnimationActive={false} />)}
        </RadarChart>
      </ResponsiveContainer>
    </div>}
  </Panel>
}
