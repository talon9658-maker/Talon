"use client"

import Link from "next/link"
import { useSearchParams } from "next/navigation"
import { BellPlus, Check, Plus } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Card } from "@/components/ui/card"
import { useAction } from "@/hooks/use-api"
import { useMarket, useWorkspace, watchLimit } from "@/hooks/use-workspace"
import { stamp } from "@/lib/talon"
import { Evidence, Heading, Panel, split } from "./desk"
import { Change, Coin } from "./quote"
import { CandleChart } from "./trend"

export function AssetAnalysis({ ticker }: Readonly<{ ticker?: string }>) {
  const { period } = useWorkspace()
  const { current, instruments, loading, error, watched, quotes, changeWatch, fresh } = useMarket()
  const id = useSearchParams().get("instrument")
  const action = useAction()
  const asset = ticker ? instruments.find((item) => item.ticker === ticker)
    : id ? instruments.find((item) => item.id === id) : current ?? instruments[0]
  if (!asset) return <Panel title="币种分析" note={error ?? (loading ? "正在读取目录…" : "暂无匹配的现货交易对")}>
    <Link href="/markets" className="underline">查看市场监控</Link>
  </Panel>
  const quote = quotes.get(asset.id)
  const limited = asset.watched ? watched.length === 1 : watched.length >= watchLimit
  return (
    <>
      <Heading title="币种分析" note={"报价时间 · " + stamp(quote?.observed_at)} tag={"现货 · " + period} />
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
          ]} />
          <Button className="mt-auto" variant="outline" nativeButton={false} render={<Link href={"/strategies?instrument=" + asset.id} />}>
            <BellPlus />预览策略
          </Button>
        </Panel>
      </div>
    </>
  )
}
