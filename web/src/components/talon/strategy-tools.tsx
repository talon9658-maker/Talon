import { Bell, BellOff, Download, Plus, Upload, ListTree, Trash2, CircleSlash } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { useAction } from "@/hooks/use-api"
import { ApiError, stamp, write } from "@/lib/talon"

interface Signature { unit: string, windows: string[], markets: string[] }
export type Catalog = Record<string, Signature>
export interface Leaf {
  indicator: string
  market: string
  window: string
  unit: string
  cmp: string
  value: string
}
interface Group { op: string, children: ConditionNode[], minimum?: number }
export type ConditionNode = Leaf | Group
export interface Definition {
  schema: number
  scope: string
  clock: string
  mode: string
  sample_group?: string
  confirm_windows: number
  instrument_ids?: string[]
  root: ConditionNode
  final?: ConditionNode
  escalation?: ConditionNode
}

export const scopes: Record<string, string> = {
  spot: "全部现货", watch: "我的自选", static: "指定交易对", perpetual: "全部永续合约",
  matched_usdt_spot_perpetual: "现货与永续配对", all: "全部市场",
}
const markets: Record<string, string> = { spot: "现货", perpetual: "永续合约", asset: "资产情报" }
const operators: Record<string, string> = { AND: "全部满足", OR: "任一满足", NOT: "条件不成立", K_OF_N: "至少满足指定项数" }
const comparisons: Record<string, string> = { gt: "大于", gte: "大于等于", lt: "小于", lte: "小于等于", eq: "等于", ne: "不等于" }
const indicators: Record<string, string> = {
  "I01.return": "价格涨跌幅", "I02.range": "价格振幅", "I02.range_rolling": "滚动价格振幅",
  "I02.prior_range": "突破前振幅", "I02.position": "区间价格位置", "I09.volume_ratio": "成交量比",
  "I10.volume_rank": "成交额历史分位", "I10.volume_q95_met": "成交额达到第 95 百分位",
  "I10.oi_growth_rank": "持仓增幅历史分位", "I17.large_net": "大单净流入",
  "I17.large_positive_buckets": "大单净流入的 5 分钟区间数", "I17.large_share": "大单成交占比",
  I26: "合约持仓变化率", "I30.balance": "主动买卖净额占比", "I37.official_policy": "官方政策重要度",
  quote_volume: "成交额", "quote_volume.rolling": "滚动成交额", volume_streak: "连续放量期数",
  cross_prior_high: "突破前期高点", confirmed_negative_news: "已确认负面新闻数",
  related_news: "相关新闻数", taker_sell_share: "主动卖出占比",
}

export function periodName(value: string) {
  return value.replace("close:", "").replace("m", " 分钟").replace("h", " 小时").replace("d", " 天")
}

function unit(node: Leaf) {
  if (node.indicator === "I09.volume_ratio") return "倍"
  if (node.unit === "ratio") return "%"
  if (node.unit === "score") return "分"
  if (node.unit === "count") return node.indicator.includes("news") ? "条" : "次"
  return node.unit
}

// Move the decimal point as text so a round trip never rounds a stored threshold.
function shiftPercent(value: string, direction: 2 | -2) {
  const sign = value.startsWith("-") ? "-" : ""
  const [whole, fraction = ""] = value.slice(sign.length).split(".")
  const digits = "00" + whole + fraction + "00"
  const point = whole.length + 2 + direction
  const integer = digits.slice(0, point).replace(/^0+(?=\d)/, "") || "0"
  const decimal = digits.slice(point).replace(/0+$/, "")
  return sign + integer + (decimal ? "." + decimal : "")
}

function toggleIndicator(node: Leaf) {
  return node.indicator === "cross_prior_high" || node.indicator === "I10.volume_q95_met"
}

export function reading(node: Leaf, value: string) {
  if (!value) return "暂无数值"
  if (!/^-?\d+(\.\d+)?$/.test(value)) return value
  if (toggleIndicator(node) && ["0", "1"].includes(value)) return value === "1" ? "是" : "否"
  return (unit(node) === "%" ? shiftPercent(value, 2) : value) + " " + unit(node)
}

export function describe(node: ConditionNode): string {
  if ("children" in node) {
    const label = node.op === "K_OF_N" ? "至少满足 " + node.minimum + " 项" : operators[node.op]
    return label + "（" + node.children.map(describe).join("；") + "）"
  }
  const threshold = node.value ? reading(node, node.value) : "待输入"
  return [markets[node.market], periodName(node.window), indicators[node.indicator] ?? node.indicator, comparisons[node.cmp], threshold].join(" ")
}

export function defaultLeaf(market: string): Leaf {
  return {indicator: "I01.return", market, window: "5m", unit: "ratio", cmp: "gte", value: "0.05"}
}

export function validCondition(node: ConditionNode): boolean {
  if ("children" in node) return node.children.every(validCondition)
  return /^-?\d{1,24}(\.\d{1,24})?$/.test(node.value)
}

interface ConditionProps {
  node: ConditionNode
  catalog: Catalog
  market: string
  update: (next: ConditionNode) => void
  remove?: () => void
  depth?: number
}

export const selectClass = "h-9 w-full min-w-0 truncate rounded-md border border-input bg-background px-2 text-sm text-foreground"

export function Condition({ node, catalog, market, update, remove, depth = 1 }: Readonly<ConditionProps>) {
  const discard = remove && <Button variant="ghost" size="icon-sm" title="删除条件" aria-label="删除条件" onClick={remove}><Trash2 /></Button>
  if ("children" in node) {
    const {children, minimum: required} = node
    function regroup(op: string, next: ConditionNode[], minimum = required ?? 1) {
      if (op === "K_OF_N") update({op, children: next, minimum: Math.min(minimum, next.length)})
      else update({op, children: next})
    }
    return <div className={depth > 1 ? "space-y-2 border-l-2 pl-2" : "space-y-2"}>
      <div className="flex flex-wrap items-center gap-2">
        <select className={selectClass + " max-w-44"} aria-label="匹配方式" value={node.op} onChange={event => regroup(event.target.value, children)}>
          {Object.entries(operators).map(([key, label]) => <option key={key} value={key} disabled={key === "NOT" && children.length !== 1}>{label}</option>)}
        </select>
        {node.op === "K_OF_N" && <select className={selectClass + " max-w-20"} aria-label="最少满足项数" value={node.minimum} onChange={event => regroup(node.op, children, Number(event.target.value))}>
          {children.map((_, index) => <option key={index} value={index + 1}>{index + 1} 项</option>)}
        </select>}
        {node.op !== "NOT" && depth < 8 && <Button size="sm" variant="outline" onClick={() => regroup(node.op, [...children, defaultLeaf(market)])}><Plus />添加条件</Button>}
        {children.length === 1 && <Button size="xs" variant="outline" onClick={() => update(children[0])}>取消分组</Button>}
        {discard}
      </div>
      {children.map((child, index) => <Condition key={index} node={child} catalog={catalog} market={market} depth={depth + 1}
        update={next => regroup(node.op, children.map((item, i) => i === index ? next : item))}
        remove={children.length === 1 ? undefined : () => {
          const rest = children.filter((_, i) => i !== index)
          if (rest.length === 1) update(rest[0])
          else regroup(node.op, rest)
        }} />)}
    </div>
  }
  const signature = catalog[node.indicator]
  if (!signature) return <p role="alert">指标目录缺少 {node.indicator}</p>
  const binary = toggleIndicator(node) && ["eq", "ne"].includes(node.cmp) && ["0", "1"].includes(node.value)
  const percent = unit(node) === "%"
  const switchIndicator = (indicator: string) => {
    const next = catalog[indicator]
    const marketName = next.markets.includes(node.market) ? node.market : next.markets[0]
    const window = next.windows.includes(node.window) ? node.window : next.windows[0]
    const leaf = {indicator, unit: next.unit, market: marketName, window, cmp: node.cmp, value: ""}
    update(toggleIndicator(leaf) ? {...leaf, cmp: "eq", value: "1"} : leaf)
  }
  return <div className="grid min-w-0 grid-cols-2 items-end gap-2 border-b py-2 text-xs text-muted-foreground lg:grid-cols-[1fr_1.6fr_1fr_1.1fr_1.3fr_auto] [&_label]:grid [&_label]:min-w-0 [&_label]:gap-1">
    <label>市场<select className={selectClass} value={node.market} onChange={event => update({...node, market: event.target.value})}>
      {signature.markets.map(key => <option key={key} value={key}>{markets[key]}</option>)}
    </select></label>
    <label>指标<select className={selectClass} value={node.indicator} onChange={event => switchIndicator(event.target.value)}>
      {Object.keys(catalog).map(key => <option key={key} value={key}>{indicators[key] ?? key}</option>)}
    </select></label>
    <label>统计周期<select className={selectClass} value={node.window} onChange={event => update({...node, window: event.target.value})}>
      {signature.windows.map(key => <option key={key} value={key}>{periodName(key)}</option>)}
    </select></label>
    <label>比较方式<select className={selectClass} value={node.cmp} onChange={event => update({...node, cmp: event.target.value})}>
      {Object.entries(comparisons).filter(([key]) => !binary || ["eq", "ne"].includes(key)).map(([key, label]) => <option key={key} value={key}>{label}</option>)}
    </select></label>
    {binary ? <label>是否成立<select className={selectClass} value={node.value} onChange={event => update({...node, value: event.target.value})}>
      <option value="1">是</option><option value="0">否</option>
    </select></label> : <label>阈值（{unit(node)}）
      <Input className="h-9 bg-background text-foreground tabular-nums" type="number" step="any" required value={percent && node.value ? shiftPercent(node.value, 2) : node.value}
        onChange={event => {
          const raw = event.target.value
          const value = /e/i.test(raw) ? "" : raw
          update({...node, value: value && percent ? shiftPercent(value, -2) : value})
        }} />
    </label>}
    <div className="flex items-center justify-end gap-1">
      {depth < 8 && <Button title="条件取反" aria-label="条件取反" variant="ghost" size="icon-sm" onClick={() => update({op: "NOT", children: [node]})}><CircleSlash /></Button>}
      {depth < 8 && <Button title="与新条件组成一组" aria-label="与新条件组成一组" variant="ghost" size="icon-sm" onClick={() => update({op: "AND", children: [node, defaultLeaf(market)]})}><ListTree /></Button>}
      {discard}
    </div>
  </div>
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
    {!id && <label className="flex cursor-pointer items-center gap-2 text-sm focus-within:underline"><Upload size={15} />导入草稿
      <input className="sr-only" type="file" accept=".json" disabled={action.busy} onChange={event => {
        const file = event.target.files?.[0]
        event.target.value = ""
        if (!file) return
        void action.run(async () => {
          let transfer
          try { transfer = JSON.parse(await file.text()) } catch { throw new ApiError("无法读取预警规则 JSON", 400, "invalid_json") }
          await write("strategies/import", transfer)
          refresh()
        }, "已导入草稿")
      }} />
    </label>}
    {id && <>
      <a className="flex items-center gap-2 text-sm" href={"/api/v1/" + path + "/export"} download><Download size={15} />导出</a>
      <Button size="xs" variant="outline" disabled={action.busy} onClick={() => mute(60)}><BellOff />静默 1h</Button>
      <Button size="xs" variant="ghost" disabled={action.busy} onClick={() => mute(0)}><Bell />解除静默</Button>
    </>}
    <span role="status">{action.notice}</span>
  </div>
}
