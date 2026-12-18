"use client"

import { Suspense, useState } from "react"
import { useSearchParams } from "next/navigation"
import { Eye, History, Pause, Play, Plus, Save } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import { useMarket, useWorkspace } from "@/hooks/use-workspace"
import { useApi, useAction } from "@/hooks/use-api"
import { ApiError, stamp, write, type Page } from "@/lib/talon"
import { AlertList } from "./alerts"
import { Heading, LoadState, Panel, split, Status } from "./desk"
import { FilterSelect } from "./filters"
import { Condition, StrategyTools } from "./strategy-tools"

interface Template {
  id: string
  name: string
  tree: { scope: string, clock: string }
}
interface Rule extends Template {
  state: string
  revision: number
  version: number
}
interface Version {
  version: number
  created_at: number
}
interface Preview {
  instrument_id: string
  symbol: string
  evidence: { truth: string }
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
  const asset = instruments.find((item) => item.id === id)
  const [selected, select] = useState("")
  const [template, setTemplate] = useState("")
  const list = templates.data?.data ?? []
  const rule = rules.data?.data.find((item) => item.id === selected)
  const source = rule ?? list.find((item) => item.name === template) ?? list[0]
  function saved(next: Rule) {
    rules.refresh()
    select(next.id)
  }
  return <>
    <Heading title="策略与告警" note={id ? "预览交易对 · " + (asset?.symbol ?? id) : "规则版本与运行状态"}
      action={rule && <Button variant="outline" onClick={() => select("")}><Plus />新建策略</Button>} />
    <div className={split}>
      <div className="grid min-w-0 content-start gap-4">
        <Panel title="监控规则">
          <StrategyTools key={rule?.id} id={rule?.id} refresh={rules.refresh} />
          <LoadState source={rules} empty={!rules.data?.data.length && "暂无规则"} />
          {rules.data?.data.map((item) => <button key={item.id} type="button" aria-pressed={rule === item}
            className="flex flex-wrap justify-between gap-2 rounded-md p-2 text-left hover:bg-muted aria-pressed:bg-muted" onClick={() => select(item.id)}>
            <strong className="wrap-anywhere">{item.name} · v{item.version}</strong><Status>{item.state}</Status>
          </button>)}
        </Panel>
        <Panel title={rule ? rule.name + " · v" + rule.version : "从模板创建"}
          action={!rule && source && <FilterSelect label="策略模板" options={list.map((item) => item.name)} value={source.name} onChange={setTemplate} />}>
          <LoadState source={templates} />
          {source && <Editor key={[rule?.revision, source.id, id].join(":")} source={source} rule={rule} instrument={id} saved={saved} refresh={rules.refresh} />}
        </Panel>
      </div>
      <Panel title="待确认提醒" action={<Status tone="warning">{pending.length} 条</Status>}><AlertList pendingOnly /></Panel>
    </div>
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
  const [definition, setDefinition] = useState(JSON.stringify(source.tree, null, 2))
  const [preview, setPreview] = useState<Page<Preview>>()
  const [conflict, setConflict] = useState(false)
  const action = useAction()
  const instrument_ids = instrument ? [instrument] : []
  function tree() {
    try {
      return JSON.parse(definition)
    } catch {
      throw new ApiError("策略定义 JSON 格式错误", 422, "invalid_tree")
    }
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
        : await write<Page<Preview>>("strategies/preview", { tree: tree(), instrument_ids })
      setPreview(result)
    }, version ? "已预览 v" + version : "已预览当前定义")
  }
  function activate(mode: "observation" | "strict") {
    if (!rule) return
    const confirmed = mode === "strict"
    if (confirmed && !window.confirm("正式启用已保存的 " + rule.name + " v" + rule.version + "？")) return
    void change(path + "/activate", { mode, confirmed, revision: rule.revision, version: rule.version })
  }
  const dirty = name !== source.name || definition !== JSON.stringify(source.tree, null, 2)
  return <fieldset disabled={action.busy} className="grid min-w-0 gap-3">
    <Input aria-label="策略名称" value={name} onChange={(event) => setName(event.target.value)} />
    <Condition definition={definition} update={value => { setDefinition(value); setPreview(undefined) }} />
    <label className="space-y-2 text-xs text-muted-foreground">策略定义 · JSON
      <Textarea className="field-sizing-fixed h-52 font-mono text-xs text-foreground" value={definition} onChange={(event) => {
        setDefinition(event.target.value)
        setPreview(undefined)
        action.setNotice("")
      }} />
    </label>
    <div className="flex flex-wrap gap-2">
      <Button size="sm" variant="outline" onClick={() => runPreview()}><Eye />预览</Button>
      <Button size="sm" disabled={!name.trim() || (!!rule && !dirty)} onClick={() => {
        let parsed
        try { parsed = tree() } catch { action.setNotice("策略定义 JSON 格式错误"); return }
        if (rule) void change(path + "/versions", { name, definition: parsed, base_revision: rule.revision })
        else void change("strategies", { name, tree: parsed })
      }}><Save />{rule ? "保存新草稿版本" : "保存草稿"}</Button>
      {rule && !dirty && <>
        <Button size="sm" variant="outline" disabled={rule.state === "observation"} onClick={() => activate("observation")}><Eye />观察</Button>
        <Button size="sm" variant="outline" disabled={rule.state === "enabled"} onClick={() => activate("strict")}><Play />正式启用</Button>
        <Button size="sm" variant="outline" disabled={rule.state === "paused"} onClick={() => change(path, { state: "paused", revision: rule.revision }, "PUT")}><Pause />暂停</Button>
      </>}
    </div>
    <p role="status">{action.notice}</p>
    {conflict && <Button variant="outline" onClick={refresh}><History />放弃本次编辑并加载最新版本</Button>}
    {preview && <div className="max-h-52 divide-y overflow-auto">
      <p>{stamp(preview.as_of)} · {preview.data.length} 个交易对</p>
      {preview.data.map((row) => <details key={row.instrument_id} className="py-2">
        <summary className="cursor-pointer">{row.symbol} · {row.evidence.truth}</summary>
        <pre className="overflow-auto text-xs">{JSON.stringify(row.evidence, null, 2)}</pre>
      </details>)}
    </div>}
    <LoadState source={versions} />
    {rule && versions.data?.data.map((item) => <div key={item.version} className="flex flex-wrap items-center gap-2 text-xs">
      <span className="mr-auto">v{item.version} · {stamp(item.created_at)}</span>
      <Button size="xs" variant="ghost" onClick={() => runPreview(item.version)}><Eye />预览版本</Button>
      {item.version !== rule.version && <Button size="xs" disabled={dirty} variant="outline" onClick={() => change(path, { revision: rule.revision, restore_version: item.version }, "PUT")}><History />恢复为新草稿</Button>}
    </div>)}
  </fieldset>
}
