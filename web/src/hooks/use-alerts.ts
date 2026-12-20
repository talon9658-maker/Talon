import { useApi } from "./use-api"
import { pages, write } from "@/lib/talon"

interface Alert {
  id: string
  symbol: string
  severity: string
  condition_state: string
  acknowledged_at: number | null
}
interface StrategyAlert extends Alert {
  signal_id: string
  name: string
  version: number
  created_at: number
  muted_until: number | null
  ignored_at: number | null
  resolved_at: number | null
  revision?: number
}
interface AnomalyAlert extends Alert {
  trigger_event_id: string
  observed_at: number
  kind: string
  value: number
  threshold: number
}
export type AlertItem = StrategyAlert | AnomalyAlert
export type AlertAction = "ack" | "mute" | "resolve" | "ignore"

export function alertStatus(item: AlertItem) {
  if ("signal_id" in item) {
    if (item.resolved_at) return "已解决"
    if (item.ignored_at) return "已忽略"
  }
  if (item.acknowledged_at) return "已确认"
  return "待确认"
}

export function useAlerts() {
  const strategies = useApi("alerts?limit=100", 30000, pages<StrategyAlert>)
  const anomalies = useApi("anomaly-alerts?limit=100", 30000, pages<AnomalyAlert>)
  const rows = [...(strategies.data ?? []), ...(anomalies.data ?? [])]
  rows.sort((a, b) => alertTime(b) - alertTime(a))
  const pending = rows.filter((row) => alertStatus(row) === "待确认")
  async function submit(item: AlertItem, action: AlertAction) {
    if ("signal_id" in item) {
      if (action === "ack" && item.revision == null) {
        await write("strategy-alerts/" + item.id + "/ack", undefined, "PUT")
        return
      }
      const until = action === "mute" ? Date.now() + 3600000 : undefined
      await write("alerts/" + item.id + "/actions", { action, revision: item.revision, until })
    } else {
      await write("anomaly-alerts/" + item.id + "/ack", undefined, "PUT")
    }
  }
  function changeAlert(item: AlertItem, action: AlertAction) {
    return submit(item, action).finally("signal_id" in item ? strategies.refresh : anomalies.refresh)
  }
  async function acknowledgeRecovered(items: AlertItem[]) {
    let failed = 0
    for (const item of items) {
      if (item.condition_state !== "recovered" || alertStatus(item) !== "待确认") continue
      try { await submit(item, "ack") } catch { failed++ }
    }
    strategies.refresh()
    anomalies.refresh()
    return failed
  }
  return { strategies, anomalies, rows, pending, changeAlert, acknowledgeRecovered }
}

export function alertTime(item: AlertItem) {
  return "signal_id" in item ? item.created_at : item.observed_at
}
