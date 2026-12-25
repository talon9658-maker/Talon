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
      <p>近 24 小时已保存 {spot.baseline_window_hours ?? hours} 个完整小时，其中最近连续 {hours} 小时</p>
      {spot.baseline_gap_hour && <p>基准中断或未采集的小时从 {stamp(spot.baseline_gap_hour)} 开始，该小时不计入连续基准</p>}
      {spot.flow_hours === 0 && <p>大单流历史为 0 的当前原因为{hours < 24 ? "连续成交基准未满 24 小时" : spot.baseline_trades < 200 ? "基准成交未满 200 笔" : "等待启用大单阈值后的完整小时收盘"}。阈值就绪后才开始累计大单流历史。</p>}
      {spot.latest_flow_hour && <p>最新完整大单流收盘 {stamp(spot.latest_flow_hour)}</p>}
      {spot.latest_profile_hour && <p>最新完整成交分布收盘 {stamp(spot.latest_profile_hour)}</p>}
      {spot.recovered_trades > 0 && <p>近 72 小时已补采 {spot.recovered_trades.toLocaleString("zh-CN")} 笔成交</p>}
      {spot.last_gap && <p>近 72 小时最近缺口 {stamp(spot.last_gap)}</p>}
      {stale && <p>等待成交确认 · 最新分钟 {stamp(spot.last_minute)}</p>}
      {interrupted && <p>本小时存在缺口，下一完整小时重新累计基准</p>}
      {estimate && <p>持续完整采集时，预计 {stamp(estimate)} 开始识别大单</p>}
      <p>正式分使用近 30 天历史，流量、分布和盘口因子各需 {spot.minimum_hours} 个有效历史小时，最新收盘小时单独计分。</p>
      <p>成交序列缺口会中断连续基准。历史样本保留在各自的统计窗口中，重新采集后继续累计。</p>
    </div>
    <p className="pt-1 font-medium">实时盘口 ±1% · {depth}</p>
    <p className="text-muted-foreground">正式风险分盘口历史 {spot.depth_hours} / {spot.minimum_hours} 小时</p>
    {spot.depth_status === "OK" && <p className="text-muted-foreground">已覆盖价格档位 {coverage}</p>}
  </div>
}
