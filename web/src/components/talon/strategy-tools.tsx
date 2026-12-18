import { useState } from "react"
import { Bell, BellOff, Download, Plus, Upload } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { useAction, useApi } from "@/hooks/use-api"
import { ApiError, stamp, write } from "@/lib/talon"
import { LoadState } from "./desk"
import { FilterSelect } from "./filters"

interface Signature {unit: string, windows: string[], markets: string[]}
interface ConditionProps { definition: string, update: (value: string) => void }

export function Condition({ definition, update }: Readonly<ConditionProps>) {
  const catalog = useApi<{data: Record<string, Signature>}>("strategy-indicators")
  const [selected, select] = useState("")
  const action = useAction()
  const entries = catalog.data?.data ?? {}
  const names = Object.keys(entries).sort()
  const name = selected || names[0]
  const current = entries[name]
  return <details>
    <summary className="cursor-pointer">添加指标条件</summary>
    <LoadState source={catalog} />
    {current && <form key={name} className="mt-3 grid gap-2 text-sm" onSubmit={event => {
      event.preventDefault()
      const fields = Object.fromEntries(new FormData(event.currentTarget))
      void action.run(async () => {
        let tree
        try { tree = JSON.parse(definition) } catch { throw new ApiError("请先修正 JSON", 422, "invalid_tree") }
        if (!tree?.root) throw new ApiError("缺少根条件", 422, "invalid_tree")
        const child = { indicator: name, unit: current.unit, ...fields }
        if (Array.isArray(tree.root.children) && ["AND", "OR"].includes(tree.root.op)) tree.root.children.push(child)
        else tree.root = {op: "AND", children: [tree.root, child]}
        update(JSON.stringify(tree, null, 2))
      }, "已添加到当前定义")
    }}>
      <FilterSelect label="策略指标" options={names} value={name} onChange={select} />
      <div className="flex flex-wrap gap-2 [&_select]:rounded-md [&_select]:border [&_select]:bg-background [&_select]:p-2">
        <select name="market" aria-label="适用市场">{current.markets?.map(m => <option key={m}>{m}</option>)}</select>
        <select name="window" aria-label="指标周期">{current.windows?.map(w => <option key={w}>{w}</option>)}</select>
        <select name="cmp" aria-label="比较符"><option value="gt">大于</option><option value="gte">至少</option><option value="lt">小于</option><option value="lte">至多</option></select>
      </div>
      <Input name="value" type="number" step="any" required placeholder={"阈值 · " + current.unit} aria-label="指标阈值" />
      <Button type="submit" variant="outline"><Plus />添加条件</Button>
    </form>}
    <span role="status">{action.notice}</span>
  </details>
}

export function StrategyTools({id, refresh}: Readonly<{id?: string, refresh: () => void}>) {
  const action = useAction()
  const path = "strategies/" + id
  function mute(minutes: number) {
    void action.run(async () => {
      const saved = await write<{muted_until: number}>(path + "/mute/" + minutes, undefined, "PUT")
      action.setNotice(minutes ? "静默至 " + stamp(saved.muted_until) : "静默已解除")
      refresh()
    })
  }
  return <div className="flex flex-wrap items-center gap-2">
    <label className="flex cursor-pointer items-center gap-2 text-sm focus-within:underline"><Upload size={15} />导入草稿
      <input className="sr-only" type="file" accept=".json" disabled={action.busy} onChange={event => {
        const file = event.target.files?.[0]
        event.target.value = ""
        if (!file) return
        void action.run(async () => {
          let transfer
          try { transfer = JSON.parse(await file.text()) } catch { throw new ApiError("无法读取策略 JSON", 400, "invalid_json") }
          await write("strategies/import", transfer)
          refresh()
        }, "已导入草稿")
      }} />
    </label>
    {id && <>
      <a className="flex items-center gap-2 text-sm" href={"/api/v1/" + path + "/export"} download><Download size={15} />导出</a>
      <Button size="xs" variant="outline" disabled={action.busy} onClick={() => mute(60)}><BellOff />静默 1h</Button>
      <Button size="xs" variant="ghost" disabled={action.busy} onClick={() => mute(0)}><Bell />解除静默</Button>
    </>}
    <span role="status">{action.notice}</span>
  </div>
}
