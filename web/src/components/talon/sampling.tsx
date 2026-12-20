import type { SpotRadar } from "@/hooks/use-radar"
import { stamp } from "@/lib/talon"

export function Sampling({ spot }: { spot: SpotRadar }) {
  const asOf = spot.sampled_at
  const hours = spot.baseline_hours
  if (hours == null) return <p>等待采集诊断数据</p>
  const stale = !spot.last_minute || (asOf != null && asOf - spot.last_minute > 180000)
  const interrupted = asOf && spot.last_gap && spot.last_gap >= Math.floor(asOf / 3600000) * 3600000
  const estimate = asOf && !stale && !interrupted && hours < 24 && spot.baseline_trades >= 200
    ? (Math.floor(asOf / 3600000) + 24 - hours) * 3600000 : null
  const baseline = hours < 24 ? "基准预热中" : spot.baseline_trades < 200 ? "成交不足 200 笔" : "大单阈值已就绪"
  const coverage = spot.depth_bps ? "±" + spot.depth_bps / 100 + "%" : "不足 ±0.1%"
  const depth = spot.depth_status !== "OK" ? "等待有效盘口" : spot.depth_bps < 100 ? "覆盖不足" : spot.depth_ready ? "已就绪" : "积累 5 分钟连续盘口"
  return <div className="space-y-1 border-t pt-3 text-xs leading-relaxed tabular-nums">
    <div className="flex flex-wrap justify-between gap-1 font-medium"><span>连续成交基准 {hours} / 24 小时</span><span>{baseline}</span></div>
    <progress className="h-1.5 w-full accent-primary" aria-label="连续成交基准" value={hours} max={24} />
    <div className="text-muted-foreground">
      <p>基准成交 {spot.baseline_trades.toLocaleString("zh-CN")} 笔 · 至少 200 笔</p>
      {spot.recovered_trades > 0 && <p>近 72 小时已补采 {spot.recovered_trades.toLocaleString("zh-CN")} 笔成交</p>}
      {spot.last_gap && <p>近 72 小时最近缺口 {stamp(spot.last_gap)}</p>}
      {stale && <p>等待成交确认 · 最新分钟 {stamp(spot.last_minute)}</p>}
      {interrupted && <p>本小时存在缺口，下一完整小时重新累计基准</p>}
      {estimate && <p>持续完整采集时，预计 {stamp(estimate)} 开始识别大单</p>}
      <p>正式分使用近 30 天历史，最新收盘小时单独计分</p>
    </div>
    <p className="pt-1 font-medium">盘口要求 ±1% · {depth}</p>
    {spot.depth_status === "OK" && <p className="text-muted-foreground">已覆盖价格档位 {coverage}</p>}
  </div>
}
