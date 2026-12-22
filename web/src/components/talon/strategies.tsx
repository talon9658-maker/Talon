"use client"

import { useListPage } from "./filters"
import { Suspense, useState } from "react"
import { useSearchParams } from "next/navigation"
import { Eye, History, Pause, Play, Plus, Save } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { useMarket, useWorkspace } from "@/hooks/use-workspace"
import { useApi, useAction } from "@/hooks/use-api"
import { ApiError, stamp, write, type Page } from "@/lib/talon"
import { AlertList } from "./alerts"
import { Heading, LoadState, Panel, split, Status } from "./desk"
import { Condition, StrategyTools, defaultLeaf, describe, periodName, reading, scopes, selectClass, validCondition,
  type Catalog, type Definition, type ConditionNode } from "./strategy-tools"

interface Template {
  id: string
  name: string
  tree: Definition
  note?: string
}
interface Rule extends Template {
  state: string
  revision: number
  version: number
}
interface Version {
  tree: Definition
  version: number
  created_at: number
}
interface Result {
  truth: string
  observation?: { value: string, reason?: string, observed_at?: number }
  children?: Result[]
}
interface Preview {
  instrument_id: string
  symbol: string
  evidence: Result
  final?: Result
  escalation?: Result
}

const states: Record<string, string> = {draft: "草稿", observation: "观察中", enabled: "已启用", paused: "已暂停"}
const truth: Record<string, string> = {TRUE: "满足", FALSE: "未满足", UNKNOWN: "数据不足"}
const groups: Record<string, string> = {"": "默认分类", opportunity: "机会", risk: "风险", news: "情报", unclassified: "未分类"}
const sections = {root: "触发条件", final: "最后一个周期额外确认", escalation: "升级提醒条件"}
const sectionsKeys = ["root", "final", "escalation"] as const

function evidenceText(node: ConditionNode, result: Result): string[] {
  if ("children" in node) {
    return node.children.flatMap((child, index) => {
      const evidence = result.children?.[index]
      return evidence ? evidenceText(child, evidence) : []
    })
  }
  const observed = result.observation
  const detail = observed?.reason || (observed && "实际 " + reading(node, observed.value))
  return [[truth[result.truth], describe(node), detail, observed?.observed_at ? stamp(observed.observed_at) : ""].filter(Boolean).join(" · ")]
}

export function Strategies() {
  return <Suspense><StrategyDesk /></Suspense>
}

function StrategyDesk() {
  const rules = useApi<Page<Rule>>("strategies")
  const templates = useApi<Page<Template>>("strategy-templates")
  const { pending } = useWorkspace()
  const { instruments } = useMarket()
  const id = useSearchParams().get("instrument")
  const asset = instruments.find(item => item.id === id)
  const [selected, select] = useState("")
  const [open, setOpen] = useState(Boolean(id))
  const [template, setTemplate] = useState("")
  const list = templates.data?.data ?? []
  const rulePage = useListPage("监控规则", rules.data?.data)
  const templatePage = useListPage("预警模板", list)
  const rule = rules.data?.data.find(item => item.id === selected)
  const source = selected ? rule : list.find(item => item.id === template) ?? list[0]
  function saved(next: Rule) {
    rules.refresh()
    select(next.id)
    setOpen(false)
  }
  function edit(ruleId = "", templateId = "") {
    select(ruleId)
    setTemplate(templateId)
    setOpen(true)
  }
  return <>
    <Heading title="预警中心" note={id ? "预览交易对 · " + (asset?.symbol ?? id) : "预警规则版本与运行状态"}
      action={<Button onClick={() => edit()}><Plus />新建预警</Button>} />
    <div className={split}>
      <div className="grid min-w-0 content-start gap-4">
        <Panel title="预警规则" action={<StrategyTools refresh={rules.refresh} />}>
          <LoadState source={rules} empty={!rules.data?.data.length && "暂无规则"} />
          {rulePage.rows.map(item => <button key={item.id} type="button" className="grid gap-1.5 border-b py-3 text-left last:border-0 hover:bg-muted" onClick={() => edit(item.id)}>
            <span className="flex flex-wrap justify-between gap-2"><strong className="wrap-anywhere">{item.name} · v{item.version}</strong>
              <Status tone={item.state === "enabled" ? "positive" : "neutral"}>{states[item.state] ?? item.state}</Status>
            </span>
            <span className="text-xs">{scopes[item.tree.scope]} · 每 {periodName(item.tree.clock)} 收盘 · 连续 {item.tree.confirm_windows} 次</span>
            <span className="text-xs leading-5 text-muted-foreground">{describe(item.tree.root)}</span>
          </button>)}
          {rulePage.controls}
        </Panel>
        <Panel title="从模板创建预警规则">
          <LoadState source={templates} />
          <div className="divide-y">{templatePage.rows.map(item => <button key={item.id} className="flex w-full items-center justify-between gap-3 py-3 text-left hover:bg-muted" onClick={() => edit("", item.id)}>
            <span><strong className="text-sm">{item.name}</strong>
              <span className="mt-1 block text-xs text-muted-foreground">{scopes[item.tree.scope]} · {periodName(item.tree.clock)} · 连续 {item.tree.confirm_windows} 次</span>
            </span><Plus className="size-4 shrink-0" />
          </button>)}</div>
          {templatePage.controls}
        </Panel>
      </div>
      <Panel title="待确认提醒" action={<Status tone="warning">{pending.length} 条</Status>}><AlertList pendingOnly /></Panel>
    </div>
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogContent className="max-h-[92dvh] grid-cols-[minmax(0,1fr)] overflow-y-auto sm:max-w-[min(56rem,94vw)]">
        <DialogHeader>
          <DialogTitle>{rule ? "编辑预警 · v" + rule.version : "新建预警"}</DialogTitle>
          <DialogDescription>{asset ? "仅预览 " + asset.symbol + "，保存范围以表单为准" : "按所选范围预览最多 20 个交易对"}</DialogDescription>
        </DialogHeader>
        {!rule && <label className="grid min-w-0 gap-1 text-xs">预警模板
          <select value={source?.id ?? ""} className={selectClass} onChange={e => setTemplate(e.target.value)}>
            {list.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}
          </select>
          {source?.note && <span className="leading-5 text-muted-foreground">{source.note}</span>}
        </label>}
        <LoadState source={selected ? rules : templates} />
        {open && source && <Editor key={[rule?.revision, source.id, id].join(":")} source={source} rule={rule} instrument={id} saved={saved} refresh={rules.refresh} />}
      </DialogContent>
    </Dialog>
  </>
}

interface EditorProps {
  readonly source: Template
  readonly rule?: Rule
  readonly instrument: string | null
  readonly saved: (rule: Rule) => void
  readonly refresh: () => void
}

function Editor({ source, rule, instrument, saved, refresh }: EditorProps) {
  const path = "strategies/" + rule?.id
  const versions = useApi<Page<Version>>(rule ? path + "/versions" : null)
  const [name, setName] = useState(source.name)
  const [tree, setTree] = useState(source.tree)
  const versionPage = useListPage("历史版本", versions.data?.data)
  const [tested, setTested] = useState(source.tree)
  const catalog = useApi<{data: Catalog}>("strategy-indicators")
  const { instruments } = useMarket()
  const [preview, setPreview] = useState<Page<Preview>>()
  const previewPage = useListPage("预警预览", preview?.data, String(preview?.as_of))
  const [conflict, setConflict] = useState(false)
  const action = useAction()
  const instrument_ids = instrument ? [instrument] : []
  function update(next: Definition) {
    setTree(next)
    setPreview(undefined)
    action.setNotice("")
  }
  function change(url: string, body: unknown, method: "POST" | "PUT" = "POST") {
    return action.run(async () => {
      try {
        saved(await write<Rule>(url, body, method))
      } catch (error) {
        if (error instanceof ApiError && error.status === 409) setConflict(true)
        throw error
      }
    })
  }
  function runPreview(version?: number) {
    return action.run(async () => {
      setPreview(undefined)
      const result = version ? await write<Page<Preview>>(path + "/preview", { version, instrument_ids })
        : await write<Page<Preview>>("strategies/preview", { tree, instrument_ids })
      setTested(versions.data?.data.find(item => item.version === version)?.tree ?? tree)
      setPreview(result)
    }, version ? "已预览 v" + version : "已预览当前定义")
  }
  function activate(mode: "observation" | "strict") {
    if (!rule) return
    const confirmed = mode === "strict"
    if (confirmed && !window.confirm("正式启用已保存的 " + rule.name + " v" + rule.version + "？")) return
    void change(path + "/activate", { mode, confirmed, revision: rule.revision, version: rule.version })
  }
  const dirty = name !== source.name || JSON.stringify(tree) !== JSON.stringify(source.tree)
  const ids = tree.instrument_ids ?? []
  const market = tree.scope === "perpetual" ? "perpetual" : "spot"
  const valid = sectionsKeys.every(key => !tree[key] || validCondition(tree[key])) && (tree.scope !== "static" || ids.length > 0)
  const ready = !!catalog.data && valid && !conflict
  return <fieldset disabled={action.busy} className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-4">
    <div className="grid min-w-0 grid-cols-2 gap-3 text-xs text-muted-foreground sm:grid-cols-4 [&_label]:grid [&_label]:min-w-0 [&_label]:gap-1">
      <label className="col-span-2">预警名称<Input className="h-9 text-foreground" value={name} onChange={e => setName(e.target.value)} /></label>
      <label>监控范围<select className={selectClass} value={tree.scope} onChange={event => {
        const scope = event.target.value
        update({...tree, scope, instrument_ids: scope === "static" ? instrument_ids : undefined})
      }}>{Object.entries(scopes).map(([key, label]) => <option key={key} value={key}>{label}</option>)}</select></label>
      <label>样本分类<select className={selectClass} value={tree.sample_group ?? ""} onChange={e => update({...tree, sample_group: e.target.value || undefined})}>
        {Object.entries(groups).map(([key, label]) => <option key={key} value={key}>{label}</option>)}
      </select></label>
      <label>检查时机<select className={selectClass} value={tree.clock} onChange={e => update({...tree, clock: e.target.value})}>
        {["1m", "5m", "15m", "1h", "4h"].map(key => <option key={key} value={"close:" + key}>{periodName(key)}收盘</option>)}
      </select></label>
      <label>连续确认<select className={selectClass} value={tree.confirm_windows} onChange={e => update({...tree, confirm_windows: Number(e.target.value)})}>
        {Array.from({length: 20}, (_, i) => <option key={i} value={i + 1}>{i + 1} 个周期</option>)}
      </select></label>
      <label>运行模式<select className={selectClass} value={tree.mode} onChange={e => update({...tree, mode: e.target.value})}>
        <option value="observation">观察</option><option value="strict">正式</option>
      </select></label>
    </div>
    {tree.scope === "static" && <div className="flex flex-wrap items-center gap-2">
      <select className={selectClass + " max-w-56"} aria-label="添加交易对" disabled={ids.length >= 100} value="" onChange={e => update({...tree, instrument_ids: [...ids, e.target.value]})}>
        <option value="" disabled>添加交易对（{ids.length} / 100）</option>
        {instruments.filter(item => !ids.includes(item.id)).map(item => <option key={item.id} value={item.id}>{item.symbol}</option>)}
      </select>
      {ids.map(id => <Button key={id} size="xs" variant="outline" onClick={() => update({...tree, instrument_ids: ids.filter(key => key !== id)})}>{instruments.find(item => item.id === id)?.symbol ?? id} ×</Button>)}
    </div>}
    <LoadState source={catalog} />
    {sectionsKeys.map(key => {
      const node = tree[key]
      if (!node || !catalog.data) return null
      return <section className="min-w-0 space-y-2" key={key}>
        <div className="flex flex-wrap items-center gap-2">
          <h3 className="mr-auto font-medium">{sections[key]}</h3>
          {"indicator" in node && <Button size="sm" variant="outline" onClick={() => update({...tree, [key]: {op: "AND", children: [node, defaultLeaf(market)]}})}><Plus />添加条件</Button>}
          {key !== "root" && <Button variant="ghost" size="sm" onClick={() => update({...tree, [key]: undefined})}>移除</Button>}
        </div>
        <Condition node={node} market={market} catalog={catalog.data.data} update={next => update({...tree, [key]: next})} />
        <p className="text-xs leading-5 text-muted-foreground wrap-anywhere">{describe(node)}</p>
      </section>
    })}
    <div className="flex flex-wrap gap-2">
      {(["final", "escalation"] as const).map(key => !tree[key] && <Button key={key} variant="ghost" size="xs" onClick={() => update({...tree, [key]: defaultLeaf(market)})}><Plus />{sections[key]}</Button>)}
    </div>
    {!valid && <p role="status">{tree.scope === "static" && !ids.length ? "请选择交易对" : "请填写有效的条件阈值"}</p>}
    <div className="flex flex-wrap gap-2">
      <Button size="sm" variant="outline" disabled={!ready} onClick={() => runPreview()}><Eye />预览</Button>
      <Button size="sm" disabled={!ready || !name.trim() || (!!rule && !dirty)} onClick={() => {
        if (rule) void change(path + "/versions", { name, definition: tree, base_revision: rule.revision })
        else void change("strategies", { name, tree })
      }}><Save />{rule ? "保存新草稿版本" : "保存草稿"}</Button>
      {rule && !dirty && <>
        <Button size="sm" variant="outline" disabled={rule.state === "observation"} onClick={() => activate("observation")}><Eye />观察</Button>
        <Button size="sm" variant="outline" disabled={rule.state === "enabled"} onClick={() => activate("strict")}><Play />正式启用</Button>
        <Button size="sm" variant="outline" disabled={rule.state === "paused"} onClick={() => change(path, { state: "paused", revision: rule.revision }, "PUT")}><Pause />暂停</Button>
      </>}
    </div>
    {action.notice && <p role="status">{action.notice}</p>}
    {conflict && <Button variant="outline" onClick={refresh}><History />放弃本次编辑并加载最新版本</Button>}
    {preview && <div key={previewPage.index} className="max-h-52 divide-y overflow-auto">
      <p>{stamp(preview.as_of)} · {preview.data.length} 个交易对</p>
      {previewPage.rows.map((row) => <details key={row.instrument_id} className="py-2">
        <summary className="cursor-pointer">{row.symbol} · 触发条件{truth[row.evidence.truth]}</summary>
        {sectionsKeys.map(key => {
          const result = key === "root" ? row.evidence : row[key]
          const node = tested[key]
          if (!result || !node) return null
          return <div key={key} className="space-y-1 py-2 text-xs leading-5">
            <strong>{sections[key]} · {truth[result.truth]}</strong>
            {evidenceText(node, result).map((line, index) => <p key={index}>{line}</p>)}
          </div>
        })}
      </details>)}
    </div>}
    {previewPage.controls}
    {rule && !dirty && <StrategyTools id={rule.id} refresh={refresh} />}
    <LoadState source={versions} />
    {rule && versionPage.rows.map((item) => <div key={item.version} className="flex flex-wrap items-center gap-2 text-xs">
      <span className="mr-auto">v{item.version} · {stamp(item.created_at)}</span>
      <Button size="xs" variant="ghost" onClick={() => runPreview(item.version)}><Eye />预览版本</Button>
      {item.version !== rule.version && <Button size="xs" disabled={dirty} variant="outline" onClick={() => change(path, { revision: rule.revision, restore_version: item.version }, "PUT")}><History />恢复为新草稿</Button>}
    </div>)}
    {versionPage.controls}
  </fieldset>
}
