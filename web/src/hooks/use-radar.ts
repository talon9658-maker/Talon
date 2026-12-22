import { useApi } from "./use-api"
import type { Kind } from "./use-market"

export interface Score {
  value: number | null
  coverage: number
  factors: { key: string, score: number | null, weight: number }[]
}

export interface SpotRadar {
  sampled_at: number
  recovered_trades: number
  baseline_hours: number
  baseline_window_hours?: number
  baseline_gap_hour?: number
  latest_flow_hour?: number
  latest_profile_hour?: number
  baseline_trades: number
  last_gap?: number
  last_minute?: number
  depth_bps: number
  depth_status: string
  depth_ready: boolean
  profile: (number | null)[]
  opportunity: Score
  risk: Score
  preview_opportunity: Score
  preview_risk: Score
  preview_samples: number
  preview_minimum: number
  days: number
  flow_hours: number
  profile_hours: number
  depth_hours: number
  minimum_hours: number
}

export interface RadarRow {
  spot?: SpotRadar
  previous?: Record<"opportunity" | "risk" | "preview_opportunity" | "preview_risk", number | null>
  flow_minutes: number
  instrument_id: string
  symbol: string
  market: Kind
  opportunity: Score
  risk: Score
  intensity?: { value: number | null }
  funding_flow?: string
  oi_change?: number
  news_impact_state: string
}

interface RadarView {
  data: RadarRow[]
  as_of: number
  monitored: number
  opportunity_coverage: number
  risk_coverage: number
  flow_coverage: number
}

export function useRadar() {
  return useApi<RadarView>("radar", 60000)
}

export function displayScore(row: RadarRow, kind: "opportunity" | "risk") {
  const full = row.spot?.[kind] ?? row[kind]
  const preview = kind === "opportunity" ? row.spot?.preview_opportunity : row.spot?.preview_risk
  if (full.value == null && preview?.value != null) return { score: preview, provisional: true }
  return { score: full, provisional: false }
}
