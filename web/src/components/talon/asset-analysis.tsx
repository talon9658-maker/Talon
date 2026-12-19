"use client"

import Link from "next/link"
import { useSearchParams } from "next/navigation"
import { BellPlus, Check, Plus } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Card } from "@/components/ui/card"
import { RadarEvidence } from "./radar"
import { useRadar } from "@/hooks/use-radar"
import { useApi, useAction } from "@/hooks/use-api"
import { useMarket, useWorkspace, watchLimit } from "@/hooks/use-workspace"
import { stamp } from "@/lib/talon"
import { Evidence, Heading, Panel, split } from "./desk"
import { Change, Coin } from "./quote"
import { CandleChart } from "./trend"
import { MarketInsights, qualityText } from "./market-insights"

export function AssetAnalysis({ ticker }: Readonly<{ ticker?: string }>) {
  const { period, select } = useWorkspace()
  const { current, instruments, loading, error, watched, quotes, changeWatch, fresh } = useMarket()
  const id = useSearchParams().get("instrument")
  const action = useAction()
  const asset = ticker ? instruments.find((item) => item.ticker === ticker)
    : id ? instruments.find((item) => item.id === id) : current ?? instruments[0]
  const radar = useRadar()
  const score = radar.data?.data.find((row) => row.instrument_id === asset?.id)
  const contract = useApi<{ data: { perpetual_instrument_id?: string, spot_flow_coverage: number, spot: { status: string }, open_interest_quality: string } }>(
    asset ? "contract-analysis?instrument_id=" + asset.id : null, 30000)
  const quality = contract.data?.data
  const plan = useApi<{data: {assigned: number, requested: number}}>(asset ? "monitor-pool/" + asset.asset_id : null, 15000)
  const monitor = plan.data?.data
  const inactive = monitor && monitor.assigned < 3
    ? monitor.requested >= 3 ? "L3 名额已满，正在候补" : "未开启 L3 深度监控"
    : undefined
  if (!asset) return <Panel title="币种分析" note={error ?? (loading ? "正在读取目录…" : "暂无匹配的现货交易对")}>
    <Link href="/markets" className="underline">查看市场监控</Link>
  </Panel>
  const quote = quotes.get(asset.id)
  const limited = asset.watched ? watched.length === 1 : watched.length >= watchLimit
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
            <strong className="mr-2 text-xl">{quote?.last ?? "—"}</strong><Change quote={quote} />
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          {limited && <Link href="/" className="text-xs text-muted-foreground underline">{asset.watched ? "至少保留一个资产" : "关注已满"} · 管理关注</Link>}
          <Button variant="outline" disabled={limited || action.busy} onClick={() => action.run(() => changeWatch([asset]))} aria-pressed={asset.watched}>
            {asset.watched ? <Check /> : <Plus />}{asset.watched ? "已关注" : "加入关注"}
          </Button>
          <span role="status">{action.notice}</span>
        </div>
      </Card>
      <div className={split}>
        <Panel title="价格 K 线"><CandleChart key={asset.id} asset={asset} /></Panel>
        <Panel title="分析摘要">
          <Evidence items={[
            ["报价状态", !quote ? "暂无报价" : fresh && quote.quality === "OK" ? "正常" : "已过期"],
            ["24h 成交额", quote?.quote_volume ?? "—"], ["价格步长", asset.tick],
            ["盘口状态", inactive ?? qualityText(quality?.spot.status)],
            ["5 分钟成交覆盖", inactive ? "未采集" : quality ? quality.spot_flow_coverage + " / 5 分钟" : "读取中"],
            ["永续持仓", !quality ? "读取中" : quality.perpetual_instrument_id ? qualityText(quality.open_interest_quality) : "合约数据暂不可用"],
          ]} />
          {contract.error && <p role="alert">{contract.error}</p>}
          {plan.error && <p role="alert">{plan.error}</p>}
          {score && !inactive ? <RadarEvidence row={score} /> : <Link href="/data" className="underline">{radar.error ?? "查看监控池与数据覆盖"}</Link>}
          <Button className="mt-auto" variant="outline" nativeButton={false} render={<Link href={"/strategies?instrument=" + asset.id} />}>
            <BellPlus />预览策略
          </Button>
        </Panel>
      </div>
      <MarketInsights key={asset.id} id={asset.id} asset={asset.asset_id} inactive={inactive} perpetual={quality?.perpetual_instrument_id} />
    </>
  )
}
