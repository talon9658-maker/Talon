"use client"

import Link from "next/link"
import { useRouter } from "next/navigation"
import { BellPlus, Check, Plus } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Card } from "@/components/ui/card"
import { radar } from "@/data/mockData"
import { useWorkspace, watchLimit } from "@/hooks/use-workspace"
import { Evidence, Heading, Panel, split, Status } from "./desk"
import { Change, Coin, type QuoteProps } from "./quote"
import { CandleChart } from "./trend"

export function AssetAnalysis({ asset }: QuoteProps) {
  const { applyWatchlist, watchlist, addRule, select, period } = useWorkspace()
  const router = useRouter()
  const watched = watchlist.includes(asset.id)
  const limited = watched ? watchlist.length === 1 : watchlist.length === watchLimit
  const factor = radar.find((item) => item.id === asset.id)

  function toggleWatch() {
    if (watched) applyWatchlist(watchlist.filter((id) => id !== asset.id))
    else {
      applyWatchlist([...watchlist, asset.id])
      select(asset.id)
    }
  }

  function createReminder() {
    addRule(asset.symbol)
    router.push("/strategies")
  }

  return (
    <>
      <Heading title="币种分析" note="单一资产的行情方向与信号依据" tag={"现货 · " + period + " · 样例"} />
      <Card className="flex-row flex-wrap items-center justify-between rounded-lg px-4 ring-border">
        <div className="flex items-center gap-3">
          <Coin asset={asset} />
          <div>
            <h2 className="font-medium">{asset.name} · {asset.symbol}</h2>
            <strong className="mr-2 text-xl">{asset.price}</strong><Change asset={asset} />
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          {limited && <Link href="/" className="text-xs text-muted-foreground underline">{watched ? "至少保留一个资产" : "关注已满"} · 管理关注</Link>}
          <Button variant="outline" disabled={limited} onClick={toggleWatch} aria-pressed={watched}>
            {watched ? <Check /> : <Plus />}{watched ? "已关注" : "加入关注"}
          </Button>
        </div>
      </Card>
      <div className={split}>
        <Panel title="价格 K 线" action={factor && <Status>{factor.direction}</Status>}>
          <CandleChart asset={asset} />
        </Panel>
        <Panel title="分析摘要">
          {factor ? <Evidence items={[
            ["机会分", factor.opportunity], ["风险分", factor.risk], ["主动成交", factor.flow],
            ["价格位置", factor.position], ["数据覆盖", factor.quality],
          ]} /> : <p className="text-muted-foreground">该资产暂无因子样例</p>}
          <Button className="mt-auto" variant="outline" onClick={createReminder}><BellPlus />创建提醒示例</Button>
        </Panel>
      </div>
    </>
  )
}
