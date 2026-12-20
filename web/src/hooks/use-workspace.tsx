"use client"

import { createContext, useContext, useState, useSyncExternalStore, type ReactNode } from "react"
import { useAlerts } from "./use-alerts"
import type { Period } from "@/lib/bars"
import { useMarketData, type Instrument } from "./use-market"
import { write } from "@/lib/talon"

const analysisKey = "talon.lastSpotSymbol"

function subscribeAnalysis(notify: () => void) {
  window.addEventListener("storage", notify)
  window.addEventListener(analysisKey, notify)
  return () => {
    window.removeEventListener("storage", notify)
    window.removeEventListener(analysisKey, notify)
  }
}

let sessionSymbol = ""
function lastSymbol() {
  try { return localStorage.getItem(analysisKey) ?? sessionSymbol } catch { return sessionSymbol }
}

export function rememberAnalysis(symbol: string) {
  if (symbol === lastSymbol()) return
  sessionSymbol = symbol
  try { localStorage.setItem(analysisKey, symbol) } catch { /* Storage may be disabled. */ }
  window.dispatchEvent(new Event(analysisKey))
}

function useWorkspaceState() {
  const [selected, select] = useState("")
  const [radarOrder, setRadarOrder] = useState("默认排序")
  const [quadrant, setQuadrant] = useState("全部")
  const [scope, setScope] = useState("监控池")
  const [model, setModel] = useState("参考分")
  const [selectedIds, setSelectedIds] = useState<string[]>()
  const [radarQuery, setRadarQuery] = useState("")
  const [radarPage, setRadarPage] = useState({filter: "", index: 0})
  const radarFilters = { quadrant, setQuadrant, scope, setScope, model, setModel, selectedIds, setSelectedIds,
    query: radarQuery, setQuery: setRadarQuery, radarPage, setRadarPage }
  const [query, setQuery] = useState("")
  const [period, setPeriod] = useState<Period>("4H")
  const [showAverage, setShowAverage] = useState(true)
  const [volume, setVolume] = useState(false)
  const alerts = useAlerts()
  return { radarOrder, setRadarOrder, selected, select, query, setQuery, period, setPeriod, showAverage, setShowAverage,
    volume, setVolume, radarFilters, ...alerts }
}

function useCatalog() {
  const market = useMarketData("SPOT")
  const symbol = useSyncExternalStore(subscribeAnalysis, lastSymbol, () => "")
  const lastAnalysis = market.instruments.find(item => item.symbol === symbol)
  const watched = market.instruments.filter((item) => item.watched)
  async function changeWatch(changes: Instrument[]) {
    try {
      const items = changes.map(({ asset_id, watch_revision, watched }) => ({
        asset_id, revision: watch_revision, watched: !watched,
      }))
      if (items.length === 1) {
        const { asset_id, watched, revision } = items[0]
        await write("watch/" + asset_id, { watched, revision }, "PUT")
      } else {
        // Apply additions first so a later conflict cannot empty the watchlist.
        items.sort((a, b) => Number(b.watched) - Number(a.watched))
        for (let start = 0; start < items.length; start += 50) {
          await write("watch-batch", { items: items.slice(start, start + 50) }, "PUT")
        }
      }
    } finally {
      market.refresh()
    }
  }
  return { ...market, watched, changeWatch, lastAnalysis }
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
