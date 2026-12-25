import { useState } from "react"
import Link from "next/link"
import { Download } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { useAction, useApi } from "@/hooks/use-api"
import { write } from "@/lib/talon"
import { activeHistoryJob, utcDate, type TradeReplayJob } from "./history-jobs"

interface ReplayPreview {
  enabled: boolean
  from: number
  to: number
  flow_hours: number
  profile_hours: number
  minimum_hours: number
  job: TradeReplayJob | null
}

export function TradeReplayControl({ instrument, symbol, depthPending }: Readonly<{
  instrument: string, symbol: string, depthPending: boolean
}>) {
  const source = useApi<ReplayPreview>("jobs/trade-replay/preview?instrument_id=" + instrument, 5000)
  const [open, setOpen] = useState(false)
  const [submitted, setSubmitted] = useState("")
  const action = useAction()
  const preview = source.data
  if (!preview) return source.error ? <p className="text-xs text-destructive" role="alert">{source.error}</p> : null

  const missingFlow = Math.max(0, preview.minimum_hours - preview.flow_hours)
  const missingProfile = Math.max(0, preview.minimum_hours - preview.profile_hours)
  const missing = missingFlow > 0 || missingProfile > 0
  const job = preview.job
  const awaitingJob = !!submitted && (!job || BigInt(submitted) > BigInt(job.id))
  const jobId = awaitingJob ? submitted : job?.id ?? ""
  const pending = awaitingJob || activeHistoryJob(job)
  const jobLink = "/data?tradeJob=" + encodeURIComponent(jobId) + "#history-jobs"
  return <section className="space-y-2 border-t pt-3" aria-label="正式分历史成交">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <div className="text-xs text-muted-foreground tabular-nums">
        <p className="font-medium text-foreground">正式分历史成交</p>
        <p>大单 {preview.flow_hours} / {preview.minimum_hours} 小时 · 分布 {preview.profile_hours} / {preview.minimum_hours} 小时</p>
      </div>
      {pending ? <Link className="text-sm underline" href={jobLink}>查看采集进度</Link>
        : missing && <Button variant="outline" size="sm" disabled={!preview.enabled} onClick={() => { action.setNotice(""); setOpen(true) }}><Download />采集</Button>}
    </div>
    {!preview.enabled && missing && <p className="text-xs text-muted-foreground">现货采集已暂停。<Link className="underline" href="/data#source-health">查看来源健康</Link></p>}
    {!missing && depthPending && <p className="text-xs text-muted-foreground">等待盘口采集</p>}
    {!pending && jobId && <Link className="text-xs underline" href={jobLink}>查看上次采集任务</Link>}
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>确认采集历史成交</DialogTitle>
          <DialogDescription>回放 {symbol} 的 Binance 现货聚合成交，补齐大单和成交分布样本。</DialogDescription>
        </DialogHeader>
        <div className="space-y-1 text-sm tabular-nums">
          <p>{utcDate(preview.from)} 至 {utcDate(preview.to - 1)}（UTC）</p>
          <p>正式分距离门槛还差大单 {missingFlow} 小时、成交分布 {missingProfile} 小时。</p>
          <p className="text-muted-foreground">提交后可在「数据中心 → 后台历史任务」查看进度。</p>
        </div>
        {action.notice && <p className="text-sm text-destructive" role="alert">{action.notice}</p>}
        <DialogFooter>
          <Button variant="outline" disabled={action.busy} onClick={() => setOpen(false)}>取消</Button>
          <Button disabled={action.busy || !preview.enabled || pending || !missing} onClick={() => action.run(async () => {
            try {
              const result = await write<{job_id: string}>("jobs/trade-replay", {instrument_id: instrument, to: preview.to})
              setSubmitted(result.job_id)
              setOpen(false)
            } finally {
              source.refresh()
            }
          })}>确认采集</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  </section>
}
