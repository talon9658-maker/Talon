"use client"

import { useListPage } from "./filters"
import { useState } from "react"
import { Plus } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Checkbox } from "@/components/ui/checkbox"
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog"
import { useMarket, watchLimit } from "@/hooks/use-workspace"
import { useAction } from "@/hooks/use-api"
import type { Instrument } from "@/hooks/use-market"
import { Coin } from "./quote"

export function WatchDialog() {
  const { instruments, watched, changeWatch, error } = useMarket()
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState("")
  const [snapshot, setSnapshot] = useState<Instrument[]>([])
  const [draft, setDraft] = useState<string[]>([])
  const action = useAction()
  const rows = snapshot.filter((asset) => asset.symbol.includes(query.trim().toUpperCase()))
  const page = useListPage("关注资产", rows, open ? query : "关闭")
  const changes = snapshot.filter((asset) => asset.watched !== draft.includes(asset.asset_id))
  function toggle(next: boolean) {
    if (action.busy) return
    setOpen(next)
    if (next) {
      setSnapshot([...watched, ...instruments.filter((item) => !item.watched)])
      setDraft(watched.map((item) => item.asset_id))
      setQuery("")
      action.setNotice("")
    }
  }
  return (
    <Dialog open={open} onOpenChange={toggle}>
      <DialogTrigger render={<Button variant="outline" size="sm" />}><Plus />管理关注资产</DialogTrigger>
      <DialogContent className="max-h-[90dvh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>管理关注资产</DialogTitle>
          <DialogDescription>已选 {draft.length} / {watchLimit} · 跨市场同步</DialogDescription>
        </DialogHeader>
        <Input value={query} onChange={(event) => setQuery(event.target.value)} placeholder="搜索交易对" aria-label="搜索交易对" />
        <div key={page.index} className="max-h-[42dvh] divide-y overflow-auto">
          {page.rows.map((asset) => {
            const checked = draft.includes(asset.asset_id)
            return (
              <label key={asset.id} className="flex cursor-pointer items-center gap-3 py-3 has-disabled:opacity-50">
                <Checkbox checked={checked} disabled={action.busy || (!checked && draft.length >= watchLimit)}
                  onCheckedChange={(next) => setDraft(next ? [...draft, asset.asset_id] : draft.filter((id) => id !== asset.asset_id))} />
                <Coin asset={asset} />{asset.symbol}
              </label>
            )
          })}
          {!rows.length && <p>{error ?? "没有匹配的交易对"}</p>}
        </div>
        {page.controls}
        {action.notice && <p role="alert">{action.notice}，请重新打开核对已保存的关注项。</p>}
        <DialogFooter>
          <DialogClose render={<Button variant="outline" />}>取消</DialogClose>
          <Button disabled={!changes.length || !draft.length || action.busy || !!action.notice} onClick={() => action.run(async () => {
            await changeWatch(changes)
            setOpen(false)
          })}>应用</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
