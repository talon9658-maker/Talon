import { useApi } from "./use-api"
import type { Kind } from "./use-market"

interface Score {
  value: number | null
  coverage: number
  factors: { key: string, score: number | null, weight: number }[]
}

export interface RadarRow {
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
