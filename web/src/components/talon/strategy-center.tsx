"use client"

import { useEffect, useState } from "react"
import { Check, Save } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { useAction, useApi } from "@/hooks/use-api"
import { ApiError, write } from "@/lib/talon"
import { Heading, LoadState, Panel } from "./desk"
import {
  Condition,
  defaultLeaf,
  describe,
  scopes,
  selectClass,
  validCondition,
  type Catalog,
  type ConditionNode,
  type Definition,
} from "./strategy-tools"

interface StrategyTemplate {
  id: string
  name: string
  note?: string
  tree: Definition
}

const strategyScopes = Object.entries(scopes).filter(([key]) => key !== "static")
const sections = [
  ["root", "触发条件"],
  ["final", "确认条件"],
  ["escalation", "升级条件"],
] as const

const emptyDefinition: Definition = {
  schema: 1,
  scope: "spot",
  clock: "close:1h",
  mode: "observation",
  confirm_windows: 1,
  root: defaultLeaf("spot"),
}

function cloneDefinition(tree: Definition): Definition {
  return JSON.parse(JSON.stringify(tree)) as Definition
}

export function StrategyCenter() {
  const templates = useApi<{ data: StrategyTemplate[] }>("strategy-templates")
  const catalog = useApi<{ data: Catalog }>("strategy-indicators")
  const action = useAction()
  const [name, setName] = useState("")
  const [templateId, setTemplateId] = useState("")
  const [tree, setTree] = useState<Definition>(emptyDefinition)
  const [initialized, setInitialized] = useState(false)

  useEffect(() => {
    const first = templates.data?.data[0]
    if (initialized || !first) return
    const timer = window.setTimeout(() => {
      setTemplateId(first.id)
      setName(first.name)
      setTree(cloneDefinition(first.tree))
      setInitialized(true)
    }, 0)
    return () => window.clearTimeout(timer)
  }, [initialized, templates.data])

  function update(next: Definition) {
    setTree(next)
    action.setNotice("")
  }

  function applyTemplate(id: string) {
    const template = templates.data?.data.find((item) => item.id === id)
    if (!template) return
    setTemplateId(id)
    setName(template.name)
    update(cloneDefinition(template.tree))
  }

  function save() {
    if (!name.trim() || !validCondition(tree.root)) {
      action.setNotice("请填写策略名称和有效的触发条件")
      return
    }
    void action.run(async () => {
      try {
        await write("strategies", { name: name.trim(), tree })
      } catch (error) {
        if (error instanceof ApiError && error.status === 409) {
          throw new Error("策略名称已存在，请换一个名称")
        }
        throw error
      }
    }, "策略草稿已保存，可在预警中心继续管理")
  }

  const market = tree.scope === "perpetual" ? "perpetual" : "spot"
  const selectedTemplate = templates.data?.data.find((item) => item.id === templateId)
  const indicatorCatalog = catalog.data?.data
  return (
    <>
      <Heading title="策略中心" note="定义指标策略、运行范围和触发条件" />
      <Panel title="策略配置" note="本页面只定义策略规则，不加载币种行情或 K 线">
        <div className="grid min-w-0 gap-3 sm:grid-cols-2 lg:grid-cols-4 [&_label]:grid [&_label]:min-w-0 [&_label]:gap-1">
          <label className="sm:col-span-2">策略名称
            <Input className="h-9 text-foreground" value={name} onChange={(event) => setName(event.target.value)} placeholder="例如：4 小时趋势跟随" />
          </label>
          <label>从模板开始
            <select className={selectClass} value={templateId} onChange={(event) => applyTemplate(event.target.value)}>
              <option value="" disabled>选择策略模板</option>
              {(templates.data?.data ?? []).map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
            </select>
          </label>
          <label>运行范围
            <select className={selectClass} value={tree.scope} onChange={(event) => update({ ...tree, scope: event.target.value })}>
              {strategyScopes.map(([key, label]) => <option key={key} value={key}>{label}</option>)}
            </select>
          </label>
          <label>检查时机
            <select className={selectClass} value={tree.clock} onChange={(event) => update({ ...tree, clock: event.target.value })}>
              {["1m", "5m", "15m", "1h", "4h"].map((value) => <option key={value} value={"close:" + value}>{value.replace("m", " 分钟").replace("h", " 小时")}收盘</option>)}
            </select>
          </label>
          <label>连续确认
            <select className={selectClass} value={tree.confirm_windows} onChange={(event) => update({ ...tree, confirm_windows: Number(event.target.value) })}>
              {Array.from({ length: 10 }, (_, index) => <option key={index + 1} value={index + 1}>{index + 1} 个周期</option>)}
            </select>
          </label>
          <label>运行模式
            <select className={selectClass} value={tree.mode} onChange={(event) => update({ ...tree, mode: event.target.value })}>
              <option value="observation">观察</option>
              <option value="strict">正式</option>
            </select>
          </label>
        </div>
        <p className="text-xs leading-5 text-muted-foreground">运行范围决定策略覆盖的市场，策略保存后在预警中心进行版本、预览和启停管理。</p>
      </Panel>

      <Panel title="指标条件" note="按市场、指标、周期、比较方式和阈值定义策略">
        <LoadState source={catalog} />
        {selectedTemplate?.note && <p className="text-sm text-muted-foreground">{selectedTemplate.note}</p>}
        {indicatorCatalog && sections.map(([key, title]) => {
          const node = tree[key as keyof Definition] as ConditionNode | undefined
          if (!node) return null
          return (
            <section className="min-w-0 space-y-2" key={key}>
              <div className="flex flex-wrap items-center gap-2">
                <h3 className="mr-auto font-medium">{title}</h3>
                {key === "root" && <Button size="sm" variant="outline" onClick={() => update({ ...tree, root: { op: "AND", children: [node, defaultLeaf(market)] } })}>添加条件</Button>}
                {key !== "root" && <Button size="sm" variant="ghost" onClick={() => update({ ...tree, [key]: undefined })}>移除</Button>}
              </div>
              <Condition node={node} market={market} catalog={indicatorCatalog} update={(next) => update({ ...tree, [key]: next })} />
              <p className="wrap-anywhere text-xs leading-5 text-muted-foreground">{describe(node)}</p>
            </section>
          )
        })}
        <div className="flex flex-wrap gap-2">
          {(["final", "escalation"] as const).map((key) => !tree[key] && <Button key={key} variant="ghost" size="xs" onClick={() => update({ ...tree, [key]: defaultLeaf(market) })}>添加{key === "final" ? "确认条件" : "升级条件"}</Button>)}
        </div>
        <div className="flex flex-wrap items-center gap-2 border-t pt-3">
          <Button size="sm" disabled={action.busy} onClick={save}><Save />保存策略草稿</Button>
          <span role="status" className="text-sm text-muted-foreground">{action.notice}</span>
        </div>
        <p className="flex items-center gap-1 text-xs text-muted-foreground"><Check className="size-3.5" />策略与当前币种无关，保存后由运行范围统一评估。</p>
      </Panel>
    </>
  )
}
