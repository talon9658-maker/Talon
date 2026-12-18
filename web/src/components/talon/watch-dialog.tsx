"use client"

import { useState } from "react"
import { Plus } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter,
  DialogHeader, DialogTitle, DialogTrigger,
} from "@/components/ui/dialog"
import { assets } from "@/data/mockData"
import { useWorkspace, watchLimit } from "@/hooks/use-workspace"
import { Coin } from "./quote"

export function WatchDialog() {
  const { watchlist, applyWatchlist } = useWorkspace()
  const [draft, setDraft] = useState(watchlist)
  return (
    <Dialog onOpenChange={(open) => { if (open) setDraft(watchlist) }}>
      <DialogTrigger render={<Button variant="outline" size="sm" />}>
        <Plus />管理关注资产
      </DialogTrigger>
      <DialogContent className="max-h-[90dvh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>管理关注资产</DialogTitle>
          <DialogDescription>至少保留 1 个币种，已选 {draft.length} / {watchLimit}</DialogDescription>
        </DialogHeader>
        <div className="divide-y">
          {assets.map((asset) => {
            const checked = draft.includes(asset.id)
            return (
              <label key={asset.id} className="flex cursor-pointer items-center gap-3 py-3 has-disabled:opacity-50">
                <Checkbox checked={checked} disabled={!checked && draft.length >= watchLimit}
                  onCheckedChange={(next) => setDraft(next ? [...draft, asset.id] : draft.filter((id) => id !== asset.id))} />
                <Coin asset={asset} />{asset.name}
                <span className="ml-auto text-xs text-muted-foreground">{asset.symbol}</span>
              </label>
            )
          })}
        </div>
        <DialogFooter>
          <DialogClose render={<Button variant="outline" />}>取消</DialogClose>
          <DialogClose disabled={!draft.length} render={<Button />} onClick={() => applyWatchlist(draft)}>应用</DialogClose>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
