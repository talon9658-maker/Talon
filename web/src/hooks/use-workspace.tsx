"use client"

import { createContext, useContext, useState, type ReactNode } from "react"
import { initialRules, signals, type AssetId } from "@/data/mockData"
import type { Period } from "@/lib/bars"
import { useMarketData, type Instrument } from "./use-market"
import { write } from "@/lib/talon"

export const watchLimit = 4

function useWorkspaceState() {
  const [selected, select] = useState("")
  const [radarOrder, setRadarOrder] = useState("默认排序")
  const [query, setQuery] = useState("")
  const [period, setPeriod] = useState<Period>("4H")
  const [showAverage, setShowAverage] = useState(true)
  const [volume, setVolume] = useState(false)
  const [rules, setRules] = useState(initialRules)
  const [pending, setPending] = useState<readonly typeof signals[number][]>(signals)
  function acknowledge(id: AssetId) {
    setPending((items) => items.filter((item) => item.id !== id))
  }
  function addRule() {
    setRules((items) => [...items, { title: "新规则", condition: "", note: "", enabled: false }])
  }
  return { radarOrder, setRadarOrder, selected, select, query, setQuery, period, setPeriod, showAverage, setShowAverage,
    volume, setVolume, rules, setRules, pending, acknowledge, addRule }
}

function useCatalog() {
  const market = useMarketData("SPOT")
  const watched = market.instruments.filter((item) => item.watched)
  async function changeWatch(changes: Instrument[]) {
    try {
      const items = changes.map(({ asset_id, watch_revision, watched }) => ({
        asset_id, revision: watch_revision, watched: !watched,
      }))
      await write("watch-batch", { items }, "PUT")
    } finally {
      market.refresh()
    }
  }
  return { ...market, watched, changeWatch }
}

const Workspace = createContext<ReturnType<typeof useWorkspaceState> | null>(null)
const Market = createContext<ReturnType<typeof useCatalog> | null>(null)

export function WorkspaceProvider({ children }: Readonly<{ children: ReactNode }>) {
  const value = useWorkspaceState()
  const catalog = useCatalog()
  return <Workspace.Provider value={value}><Market.Provider value={catalog}>{children}</Market.Provider></Workspace.Provider>
}

export function useWorkspace() {
  const value = useContext(Workspace)
  if (!value) throw new Error("WorkspaceProvider is required")
  return value
}

export function useMarket() {
  const market = useContext(Market)
  const { selected } = useWorkspace()
  if (!market) throw new Error("WorkspaceProvider is required")
  const current = market.watched.find((item) => item.id === selected) ?? market.watched[0]
  return { ...market, current }
}
