"use client"

import Link from "next/link"
import { useSearchParams } from "next/navigation"
import { BellPlus, Check, Plus } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Card } from "@/components/ui/card"
import { RadarEvidence } from "./radar"
import { displayScore, useRadar } from "@/hooks/use-radar"
import { useApi, useAction } from "@/hooks/use-api"
import { rememberAnalysis, useMarket, useWorkspace } from "@/hooks/use-workspace"
import { useEffect } from "react"
import { stamp, request, type Page } from "@/lib/talon"
import { Evidence, Heading, Panel, split } from "./desk"
import { Change, Coin, formatPrice, formatVolume } from "./quote"
import { CandleChart } from "./trend"
import { MarketInsights, qualityText } from "./market-insights"
import type { Anomaly } from "./anomalies"

async function dayRange(id: string, signal: AbortSignal) {
  const hour = 3600000
  const to = Math.floor(Date.now() / hour) * hour
  const result = await request<Page<{ high: string, low: string, closed: boolean }>>(
    "bars?instrument_id=" + id + "&interval=1h&from=" + (to - 24 * hour) + "&to=" + to, { signal })
  const bars = result.data.filter(bar => bar.closed)
  if (bars.length !== 24) return null
  return { high: Math.max(...bars.map(bar => Number(bar.high))), low: Math.min(...bars.map(bar => Number(bar.low))) }
}

export function AssetAnalysis({ ticker }: Readonly<{ ticker?: string }>) {
  const { period, select } = useWorkspace()
  const { current, lastAnalysis, instruments, loading, error, watched, quotes, changeWatch, fresh } = useMarket()
  const id = useSearchParams().get("instrument")
  const requestedTime = Number(useSearchParams().get("at"))
  const focus = Number.isSafeInteger(requestedTime) && requestedTime >= 1500000000000 && requestedTime < 8640000000000000 ? requestedTime : undefined
  const action = useAction()
  const asset = ticker ? instruments.find((item) => item.ticker === ticker)
    : id ? instruments.find((item) => item.id === id) : lastAnalysis ?? current ?? instruments[0]
  const symbol = asset?.symbol
  useEffect(() => {
    if (symbol && (ticker || id)) rememberAnalysis(symbol)
  }, [symbol, ticker, id])
  const radar = useRadar()
  const score = radar.data?.data.find((row) => row.instrument_id === asset?.id)
  const contract = useApi<{ data: { perpetual_instrument_id?: string, spot_flow_coverage: number, spot: { status: string }, open_interest_quality: string } }>(
    asset ? "contract-analysis?instrument_id=" + asset.id : null, 30000)
  const quality = contract.data?.data
  const range = useApi(asset?.id ?? null, 60000, dayRange)
  const events = useApi<Page<Anomaly>>(asset ? "anomalies?instrument_id=" + asset.id : null, 30000)
  const triggers = events.data?.data.filter(event => event.phase === "triggered") ?? []
  const plan = useApi<{data: {assigned: number, requested: number}}>(asset ? "monitor-pool/" + asset.asset_id : null, 15000)
  const monitor = plan.data?.data
  const inactive = monitor && monitor.assigned < 3
    ? monitor.requested >= 3 ? "L3 名额已满，正在候补" : "未开启 L3 深度监控"
    : undefined
  if (!asset) return <Panel title="币种分析" note={error ?? (loading ? "正在读取目录…" : "暂无匹配的现货交易对")}>
    <Link href="/markets" className="underline">查看市场监控</Link>
  </Panel>
  const quote = quotes.get(asset.id)
  const last = fresh && quote?.quality === "OK" ? Number(quote.last) : null
  const bounds = range.data
  const position = bounds && bounds.high > bounds.low && last != null
    ? (last - bounds.low) / (bounds.high - bounds.low) * 100 : null
  const summary: string[] = []
  if (position != null && bounds && last != null) {
    if (position > 100) summary.push("现价突破近 24 根小时线高点")
    else if (position < 0) summary.push("现价跌破近 24 根小时线低点")
    else summary.push("现价处于近 24 根小时线区间的 " + position.toFixed(1) + "% 位置，距高点 " + ((bounds.high / last - 1) * 100).toFixed(2) + "%")
  }
  if (score && !inactive) {
    if (score.flow_minutes === 5 && score.funding_flow) {
      const net = Number(score.funding_flow)
      summary.push("近 5 分钟主动" + (net >= 0 ? "净买入 " : "净卖出 ") + formatVolume(String(Math.abs(net))) + " USDT")
    }
    const risk = displayScore(score, "risk")
    const previous = score.previous?.[risk.provisional ? "preview_risk" : "risk"]
    if (risk.score.value != null && previous != null) {
      const delta = risk.score.value - previous
      const change = Math.abs(delta) < .05 ? "持平" : (delta > 0 ? "上升 " : "下降 ") + Math.abs(delta).toFixed(1) + " 分"
      summary.push((risk.provisional ? "风险参考分" : "风险正式分") + "较上小时" + change)
    }
  }
  const limited = asset.watched && watched.length === 1
  const monitorHref = "/data?symbol=" + encodeURIComponent(asset.symbol) + "#pool"
  return (
    <>
      <Heading title="币种分析" note={"现货 · " + period + " · " + stamp(quote?.observed_at)} action={
        <Link className="text-sm underline" href="/radar" onClick={() => select(asset.id)}>返回市场雷达对比</Link>
      } />
      <Card className="flex-row flex-wrap items-center justify-between rounded-lg px-4 ring-border">
        <div className="flex items-center gap-3">
          <Coin asset={asset} />
          <div>
            <h2 className="font-medium">{asset.symbol}</h2>
            <strong className="mr-2 inline-block min-w-28 text-xl tabular-nums" title={quote?.last}>{formatPrice(quote?.last, asset.tick)}</strong><Change quote={quote} />
          </div>
        </div>
        <div className="flex flex-wrap gap-x-6 gap-y-2 text-xs text-muted-foreground tabular-nums">
          <div title={quote?.quote_volume}>24h 成交额 · USDT<strong className="mt-1 block text-sm text-foreground">{formatVolume(quote?.quote_volume)}</strong></div>
          <div className="w-60 max-w-full space-y-1">
            <div className="flex justify-between">近 24 根小时线
              {position != null && <strong className="text-foreground">{position > 100 ? "突破区间高点" : position < 0 ? "跌破区间低点" : "位置 " + position.toFixed(1) + "%"}</strong>}
            </div>
            <div className="relative h-1 rounded bg-muted">
              {position != null && <span className="absolute top-1/2 size-2.5 -translate-x-1/2 -translate-y-1/2 rounded-full bg-primary" style={{left: Math.min(100, Math.max(0, position)) + "%"}} />}
            </div>
            {bounds ? <div className="flex justify-between tabular-nums"><span>{bounds.low}</span><span>{bounds.high}</span></div> : range.error ?? "等待完整小时线"}
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          {limited && <Link href="/" className="text-xs text-muted-foreground underline">至少保留一个资产 · 管理关注</Link>}
          <Button variant="outline" disabled={limited || action.busy} onClick={() => action.run(() => changeWatch([asset]))} aria-pressed={asset.watched}>
            {asset.watched ? <Check /> : <Plus />}{asset.watched ? "已关注" : "加入关注"}
          </Button>
          <span role="status">{action.notice}</span>
        </div>
      </Card>
      <div className={split}>
        <Panel title="价格 K 线" note={focus ? "告警时间 · " + stamp(focus) : triggers.length ? "橙点 · 历史异动" : undefined}>
          <CandleChart key={asset.id + ":" + focus} asset={asset} events={triggers} focus={focus} />
        </Panel>
        <Panel title="综合分析" className="gap-3" action={<Link className="text-xs underline" href={monitorHref}>{inactive ? "查看监控池" : "数据质量"}</Link>}>
          {summary.length > 0 && <p className="border-l-2 border-primary pl-3 text-sm leading-6 tabular-nums">{summary.join("。") + "。"}</p>}
          {score && !inactive && <RadarEvidence row={score} />}
          {radar.error && <p role="alert">{radar.error}</p>}
          <details className="text-xs" open={!!inactive}>
          <summary className="cursor-pointer">{inactive ?? "监控状态与报价精度"}</summary>
          <Evidence items={[
            ["报价状态", !quote ? "暂无报价" : fresh && quote.quality === "OK" ? "正常" : "已过期"],
            ["价格步长", asset.tick],
            ["盘口状态", inactive ?? qualityText(quality?.spot.status)],
            ["5 分钟成交覆盖", inactive ? "未采集" : quality ? quality.spot_flow_coverage + " / 5 分钟" : "读取中"],
            ["永续持仓", !quality ? "读取中" : quality.perpetual_instrument_id ? qualityText(quality.open_interest_quality) : "合约数据暂不可用"],
          ]} />
          </details>
          {contract.error && <p role="alert">{contract.error}</p>}
          {plan.error && <p role="alert">{plan.error}</p>}
          <Button className="mt-auto" variant="outline" nativeButton={false} render={<Link href={"/strategies?instrument=" + asset.id} />}>
            <BellPlus />预览策略
          </Button>
        </Panel>
      </div>
      {events.error && <p role="alert">{events.error}</p>}
      <MarketInsights last={last} key={asset.id} id={asset.id} asset={asset.asset_id} monitorHref={monitorHref} inactive={inactive} perpetual={quality?.perpetual_instrument_id} events={triggers} />
    </>
  )
}
