"use client"

import { createContext, useContext, useState, type ReactNode } from "react"
import { useAlerts } from "./use-alerts"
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
  const alerts = useAlerts()
  return { radarOrder, setRadarOrder, selected, select, query, setQuery, period, setPeriod, showAverage, setShowAverage,
    volume, setVolume, ...alerts }
}

function useCatalog() {
  const market = useMarketData("SPOT")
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
        await write("watch-batch", { items }, "PUT")
      }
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
