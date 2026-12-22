"use client"

import { useEffect, useState } from "react"
import { Combobox } from "@base-ui/react/combobox"
import { Check, ChevronDown } from "lucide-react"
import { useApi } from "@/hooks/use-api"
import { useMarket, useWorkspace } from "@/hooks/use-workspace"
import { loadBars, steps, type Period } from "@/lib/bars"
import { assessDirection } from "@/lib/direction"
import type { IndicatorBar } from "@/lib/indicators"
import { stamp } from "@/lib/talon"
import { Coin, formatPrice } from "./quote"
import { Heading, LoadState, Panel, split } from "./desk"
import { Options } from "./filters"
import { Candlesticks, indicatorOptions, type IndicatorKey } from "./trend"
import { DirectionalGuidance } from "./asset-analysis"

const periods: Period[] = ["15m", "1H", "4H", "1D"]
const presets: Record<string, IndicatorKey[]> = {
  趋势跟随: ["ema20", "ema50", "rsi14", "macd"],
  区间观察: ["boll", "rsi14", "atr14", "vwap"],
  长线趋势: ["ma20", "ema50", "ema200", "volumeMean20"]
}
const descriptions: Record<IndicatorKey, string> = {
  ma20: "20 根收盘价的简单平均值",
  ema20: "20 根指数移动平均值",
  ema50: "50 根指数移动平均值",
  ema200: "200 根指数移动平均值",
  boll: "20 根均线 ±2 倍标准差",
  rsi14: "14 根相对强弱指数，70 / 30 为超买 / 超卖参考",
  macd: "EMA12 − EMA26 与其 9 根信号线的差值",
  atr14: "14 根平均真实波幅，用于观察波动及止损距离",
  volumeMean20: "20 根基础币成交量的平均值",
  vwap: "按 UTC 日重置的成交量加权均价，使用当前周期样本"
}

async function loadAnalysis(key: string, signal: AbortSignal) {
  const period = key.split(":")[1] as Period
  const end = Math.floor(Date.now() / steps[period]) * steps[period]
  return loadBars(key, signal, end, 120)
}

function reading(key: IndicatorKey, row: IndicatorBar | undefined, tick: string) {
  if (!row?.openClose) return { value: "等待数据", detail: "等待最近一根完整收盘 K 线" }
  const close = row.openClose[1]
  if (key === "boll")
    return {
      value:
        row.lower == null || row.upper == null
          ? "预热中"
          : formatPrice(String(row.lower), tick) + " – " + formatPrice(String(row.upper), tick),
      detail:
        row.lower == null || row.upper == null
          ? "需要连续 20 根 K 线"
          : close > row.upper
            ? "收盘突破上轨"
            : close < row.lower
              ? "收盘跌破下轨"
              : "收盘位于带内"
    }
  const field = key === "ma20" ? "mean" : key === "macd" ? "macdHist" : key
  const raw = row[field]
  if (raw == null) return { value: "预热中", detail: "需要足够的连续 K 线" }
  if (key === "rsi14")
    return {
      value: raw.toFixed(1),
      detail:
        raw >= 70
          ? "进入超买参考区"
          : raw <= 30
            ? "进入超卖参考区"
            : raw >= 55
              ? "动量偏强"
              : raw <= 45
                ? "动量偏弱"
                : "动量中性"
    }
  if (key === "macd")
    return {
      value: raw.toPrecision(5),
      detail: raw > 0 ? "柱值为正" : raw < 0 ? "柱值为负" : "柱值为零"
    }
  if (key === "atr14")
    return {
      value: formatPrice(String(raw), tick),
      detail: "相当于收盘价的 " + ((raw / close) * 100).toFixed(2) + "%"
    }
  if (key === "volumeMean20")
    return {
      value: raw.toLocaleString("zh-CN", { maximumFractionDigits: 2 }),
      detail:
        row.volume == null || raw <= 0
          ? "等待成交量"
          : "本根成交量为均量的 " + (row.volume / raw).toFixed(2) + " 倍"
    }
  return {
    value: formatPrice(String(raw), tick),
    detail: close > raw ? "收盘价在指标上方" : close < raw ? "收盘价在指标下方" : "收盘价接近指标"
  }
}

export function StrategyCenter() {
  const { instruments, current } = useMarket()
  const { period, setPeriod } = useWorkspace()
  const [selected, setSelected] = useState("")
  const [indicators, setIndicators] = useState<IndicatorKey[]>(presets.趋势跟随)
  const [loaded, setLoaded] = useState(false)
  useEffect(() => {
    const timer = window.setTimeout(() => {
      try {
        const saved: unknown = JSON.parse(
          localStorage.getItem("talon.strategyIndicators") ?? "null"
        )
        if (Array.isArray(saved))
          setIndicators(
            saved
              .filter((item): item is IndicatorKey =>
                indicatorOptions.some((option) => option.key === item)
              )
              .slice(0, 4)
          )
      } catch {
        /* Ignore unavailable storage and old settings. */
      }
      setLoaded(true)
    }, 0)
    return () => window.clearTimeout(timer)
  }, [])
  useEffect(() => {
    if (loaded) {
      try {
        localStorage.setItem("talon.strategyIndicators", JSON.stringify(indicators))
      } catch {
        /* Storage may be disabled. */
      }
    }
  }, [indicators, loaded])
  const asset = instruments.find((item) => item.id === selected) ?? current ?? instruments[0]
  const activePeriod = periods.includes(period) ? period : "4H"
  const bars = useApi(asset ? asset.id + ":" + activePeriod : null, 60000, loadAnalysis)
  const rows = bars.data?.rows ?? []
  const latest = rows.at(-1)
  const assessment = assessDirection(latest?.openClose ? rows : [])
  return (
    <>
      <Heading title="策略中心" note="技术指标分析与多周期方向" />
      <Panel title="分析设置" note="指标组合自动保存，最多显示 4 项">
        <div className="flex flex-wrap items-center gap-3">
          <Combobox.Root
            items={instruments}
            value={asset ?? null}
            itemToStringLabel={(item) => item.symbol}
            onValueChange={(item) => item && setSelected(item.id)}
          >
            <Combobox.InputGroup className="flex items-center gap-2 rounded-md border px-3">
              {asset && <Coin asset={asset} />}
              <Combobox.Input
                aria-label="策略分析币种"
                placeholder="搜索交易对"
                className="h-9 w-40 bg-transparent text-sm outline-none"
              />
              <Combobox.Trigger aria-label="展开币种">
                <ChevronDown className="size-4" />
              </Combobox.Trigger>
            </Combobox.InputGroup>
            <Combobox.Portal>
              <Combobox.Positioner sideOffset={4} className="z-50 w-64">
                <Combobox.Popup className="rounded-md border bg-popover p-1 text-popover-foreground shadow-md">
                  <Combobox.Empty className="p-2 text-sm">没有匹配的交易对</Combobox.Empty>
                  <Combobox.List className="max-h-72 overflow-auto">
                    {(item: (typeof instruments)[number]) => (
                      <Combobox.Item
                        key={item.id}
                        value={item}
                        className="flex cursor-pointer items-center gap-2 rounded px-2 py-2 text-sm data-highlighted:bg-accent"
                      >
                        <Coin asset={item} />
                        <span className="flex-1">{item.symbol}</span>
                        <Combobox.ItemIndicator>
                          <Check className="size-4" />
                        </Combobox.ItemIndicator>
                      </Combobox.Item>
                    )}
                  </Combobox.List>
                </Combobox.Popup>
              </Combobox.Positioner>
            </Combobox.Portal>
          </Combobox.Root>
          <Options label="分析周期" options={periods} value={activePeriod} onChange={setPeriod} />
          <select
            aria-label="应用指标组合"
            value=""
            onChange={(event) => setIndicators(presets[event.target.value])}
            className="h-9 rounded-md border bg-background px-2 text-sm"
          >
            <option value="" disabled>
              应用指标组合
            </option>
            {Object.keys(presets).map((name) => (
              <option key={name}>{name}</option>
            ))}
          </select>
        </div>
        <div className="flex flex-wrap gap-3">
          {indicatorOptions.map((option) => (
            <label key={option.key} className="flex items-center gap-1.5 text-xs">
              <input
                type="checkbox"
                checked={indicators.includes(option.key)}
                disabled={!indicators.includes(option.key) && indicators.length >= 4}
                onChange={() =>
                  setIndicators((value) =>
                    value.includes(option.key)
                      ? value.filter((key) => key !== option.key)
                      : [...value, option.key]
                  )
                }
              />
              {option.label}
            </label>
          ))}
        </div>
      </Panel>
      {asset && <DirectionalGuidance instrumentId={asset.id} />}
      <div className={split}>
        <Panel
          title={(asset?.symbol ?? "") + " · " + activePeriod + " K 线"}
          note="指标按已收盘 K 线计算"
        >
          {asset && (
            <Candlesticks
              key={asset.id + activePeriod}
              asset={asset}
              period={activePeriod}
              indicators={indicators}
            />
          )}
        </Panel>
        <Panel
          title="当前周期结论"
          note="固定使用 EMA20 / EMA50、价格 / EMA20、RSI、MACD 四项方向规则"
        >
          <LoadState source={bars} empty={!latest?.openClose && "最近收盘 K 线缺失，等待补采"} />
          <strong className="text-2xl">{bars.loading ? "读取中" : assessment.direction}</strong>
          <p className="text-xs text-muted-foreground">
            规则覆盖 {assessment.coverage} / 4 项 · 规则一致度{" "}
            {assessment.confidence == null ? "待计算" : assessment.confidence + "%"}
          </p>
          {assessment.evidence.map((item) => (
            <p key={item.label} className="text-sm">
              {item.label} · {item.reading}
            </p>
          ))}
          {!!assessment.opposing.length && (
            <div className="text-sm text-muted-foreground">
              <strong>反向证据</strong>
              {assessment.opposing.map((item) => (
                <p key={item.label}>
                  {item.label} · {item.reading}
                </p>
              ))}
            </div>
          )}
          <p className="text-sm">{assessment.invalidation}</p>
          {latest?.openClose && (
            <p className="text-xs text-muted-foreground">
              收盘时间 {stamp(latest.time + steps[activePeriod])} · 数据截至{" "}
              {stamp(bars.data?.asOf)}
            </p>
          )}
        </Panel>
      </div>
      <Panel title="所选指标证据" note="选择项控制图表和读数展示，方向规则的计算口径见结论栏">
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
          {indicators.map((key) => {
            const result = reading(key, latest, asset?.tick ?? "0.01")
            return (
              <article key={key} className="space-y-2 rounded-md border p-3">
                <h3 className="font-medium">
                  {indicatorOptions.find((item) => item.key === key)?.label}
                </h3>
                <p className="text-lg tabular-nums">{result.value}</p>
                <p className="text-xs">{result.detail}</p>
                <p className="text-xs leading-5 text-muted-foreground">{descriptions[key]}</p>
              </article>
            )
          })}
        </div>
        {!indicators.length && (
          <p className="text-sm text-muted-foreground">请在上方勾选要显示的指标</p>
        )}
      </Panel>
    </>
  )
}
