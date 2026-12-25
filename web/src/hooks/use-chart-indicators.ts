"use client"

import { useSyncExternalStore } from "react"

export const indicatorOptions = [
  { key: "ma20", label: "MA20" }, { key: "ema20", label: "EMA20" },
  { key: "ema50", label: "EMA50" }, { key: "ema200", label: "EMA200" },
  { key: "boll", label: "布林带" }, { key: "rsi14", label: "RSI14" },
  { key: "macd", label: "MACD" }, { key: "atr14", label: "ATR14" },
  { key: "volumeMean20", label: "成交量均线20" }, { key: "vwap", label: "日内 VWAP" },
] as const
export type IndicatorKey = typeof indicatorOptions[number]["key"]
export const defaultIndicators: readonly IndicatorKey[] = ["ma20", "ema20", "boll"]
export const maxIndicators = 4

const storageKey = "talon.candleIndicators"
let memory: string | null = null
let storageWriteFailed = false

function snapshot() {
  try {
    if (!storageWriteFailed) return window.localStorage.getItem(storageKey)
  } catch { /* Use the current session's preference when storage is unavailable. */ }
  return memory
}

function serverSnapshot() {
  return null
}

function subscribe(onChange: () => void) {
  function onStorage(event: StorageEvent) {
    if (event.key === storageKey || event.key === null) onChange()
  }
  window.addEventListener(storageKey, onChange)
  window.addEventListener("storage", onStorage)
  return () => {
    window.removeEventListener(storageKey, onChange)
    window.removeEventListener("storage", onStorage)
  }
}

function parse(raw: string | null) {
  if (raw === null) return defaultIndicators
  try {
    const saved: unknown = JSON.parse(raw)
    if (Array.isArray(saved)) {
      const valid = saved.filter((value): value is IndicatorKey => indicatorOptions.some(option => option.key === value))
      return [...new Set(valid)].slice(0, maxIndicators)
    }
  } catch { /* Invalid saved preferences fall back to the defaults. */ }
  return defaultIndicators
}

function save(indicators: readonly IndicatorKey[]) {
  memory = JSON.stringify(indicators)
  try {
    window.localStorage.setItem(storageKey, memory)
    storageWriteFailed = false
  } catch {
    storageWriteFailed = true
  }
  window.dispatchEvent(new Event(storageKey))
}

function toggleIndicator(key: IndicatorKey) {
  const current = parse(snapshot())
  if (current.includes(key)) save(current.filter(value => value !== key))
  else if (current.length < maxIndicators) save([...current, key])
}

function resetIndicators() {
  save(defaultIndicators)
}

export function useChartIndicators() {
  const raw = useSyncExternalStore(subscribe, snapshot, serverSnapshot)
  return { indicators: parse(raw), toggleIndicator, resetIndicators }
}
