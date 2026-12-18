"use client"

import { createContext, useContext, useState, type ReactNode } from "react"
import type { Period } from "@/data/demo-candles"
import { assets, initialRules, signals, type AssetId } from "@/data/mockData"

export const watchLimit = 4

function useWorkspaceState() {
  const [watchlist, setWatchlist] = useState<AssetId[]>(["btc", "eth", "sol"])
  const [selected, select] = useState<AssetId>("btc")
  const [rules, setRules] = useState(initialRules)
  const [pending, setPending] = useState<readonly typeof signals[number][]>(signals)
  const [query, setQuery] = useState("")
  const [period, setPeriod] = useState<Period>("4H")
  const [showAverage, setShowAverage] = useState(true)
  const watched = assets.filter((asset) => watchlist.includes(asset.id))
  const current = watched.find((asset) => asset.id === selected) ?? watched[0]

  function applyWatchlist(ids: AssetId[]) {
    if (!ids.length || ids.length > watchLimit) return
    setWatchlist(ids)
    if (!ids.includes(selected)) select(ids[0])
  }

  function acknowledge(id: AssetId) {
    setPending((items) => items.filter((item) => item.id !== id))
  }

  function addRule(symbol?: string) {
    setRules((items) => [...items, {
      title: (symbol ?? "示例规则 " + (items.length + 1)) + " · 价格波动",
      condition: "价格波动超过 2% · 观察窗口 15 分钟",
      note: "本地演示规则 · 未触发",
      enabled: Boolean(symbol),
    }])
  }

  return {
    watchlist, watched, current, select, applyWatchlist, rules, setRules, addRule,
    pending, acknowledge, query, setQuery, period, setPeriod, showAverage, setShowAverage,
  }
}

const Workspace = createContext<ReturnType<typeof useWorkspaceState> | null>(null)

interface WorkspaceProviderProps {
  readonly children: ReactNode
}

export function WorkspaceProvider({ children }: WorkspaceProviderProps) {
  const value = useWorkspaceState()
  return <Workspace.Provider value={value}>{children}</Workspace.Provider>
}

export function useWorkspace() {
  const workspace = useContext(Workspace)
  if (!workspace) throw new Error("WorkspaceProvider is required")
  return workspace
}
