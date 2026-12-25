import { useState } from "react"
import { useSearchParams } from "next/navigation"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { useAction } from "@/hooks/use-api"
import { useMarket } from "@/hooks/use-workspace"
import { openSession, request } from "@/lib/talon"
import { Panel } from "./desk"

interface ImportResult {
  valid_hours: number
  added_hours: number
  covered_hours: number
  minimum_hours: number
}

export function DepthHistoryImport() {
  const params = useSearchParams()
  const requested = params.get("symbol")
  const { instruments, current } = useMarket()
  const [selection, setSelection] = useState("")
  const [source, setSource] = useState("")
  const [file, setFile] = useState<File>()
  const [result, setResult] = useState<ImportResult>()
  const action = useAction()
  const asset = instruments.find(item => item.id === selection) ?? instruments.find(item => item.symbol === requested) ?? current ?? instruments[0]

  return <Panel title="现货盘口补采" note="导入已有的 Binance 现货历史深度 CSV，补算近 30 天的盘口小时样本。">
    <form className="space-y-3" onSubmit={event => {
      event.preventDefault()
      if (!asset || !file || !source.trim()) return
      setResult(undefined)
      if (file.size > 24 * 1024 * 1024) {
        action.setNotice("文件超过 24 MiB，请按日期拆分后导入")
        return
      }
      void action.run(async () => {
        const { csrf_token } = await openSession()
        const query = new URLSearchParams({ instrument_id: asset.id, source: source.trim() })
        setResult(await request<ImportResult>("depth/history/import?" + query, {
          method: "POST", body: file, headers: { "Content-Type": "text/csv; charset=utf-8", "X-Talon-CSRF": csrf_token },
        }))
      })
    }}>
      <div className="grid gap-3 text-xs sm:grid-cols-2 lg:grid-cols-3 [&_label]:grid [&_label]:min-w-0 [&_label]:gap-1">
        <label>盘口交易对
          <select className="h-8 min-w-0 rounded-lg border border-input bg-background px-2 text-sm" value={asset?.id ?? ""}
            disabled={action.busy || !asset} onChange={event => { setSelection(event.target.value); setResult(undefined) }}>
            {instruments.map(item => <option key={item.id} value={item.id}>{item.symbol}</option>)}
          </select>
        </label>
        <label>数据来源名称
          <Input required maxLength={160} value={source} disabled={action.busy}
            onChange={event => { setSource(event.target.value); setResult(undefined) }} placeholder="归档供应商或自有采集名称" />
        </label>
        <label>历史深度 CSV
          <Input required type="file" accept=".csv,text/csv" disabled={action.busy}
            onChange={event => { setFile(event.target.files?.[0]); setResult(undefined) }} />
        </label>
      </div>
      <details className="space-y-1 text-xs text-muted-foreground">
        <summary className="cursor-pointer">CSV 格式</summary>
        <p className="wrap-anywhere font-mono">venue,market,symbol,observed_at_ms,covered,bid_1pct_usdt</p>
        <p>使用 UTF-8，交易所填 binance，市场填 SPOT，UTC 毫秒时间升序排列。覆盖 ±1% 时填 true 和买盘挂单金额，覆盖不足时填 false 并留空金额。单个文件最大 24 MiB。</p>
      </details>
      <Button type="submit" size="sm" disabled={!asset || !source.trim() || !file || action.busy}>{action.busy ? "补算中…" : "导入并补算"}</Button>
      {action.notice && <p role="alert" className="text-xs text-destructive">{action.notice}</p>}
      {result && <p role="status" className="text-xs tabular-nums">
        文件可用 {result.valid_hours} 小时，新增 {result.added_hours} 小时。近 30 天覆盖 {result.covered_hours} / {result.minimum_hours} 小时。
        {result.valid_hours === 0 && " 请检查日期、±1% 档位覆盖及采样连续性。"}
      </p>}
    </form>
  </Panel>
}
