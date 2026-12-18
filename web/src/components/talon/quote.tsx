"use client"

import { useState } from "react"
import Image from "next/image"
import type { Instrument, Quote } from "@/hooks/use-market"
import { Status } from "./desk"

const logos: Record<string, string> = { BTC: "bitcoin-com", ETH: "ethereum-org", SOL: "solana-com", BNB: "bnbchain-org" }
export interface QuoteProps { readonly asset: Instrument }

export function Coin({ asset }: QuoteProps) {
  const [failed, setFailed] = useState("")
  const local = logos[asset.ticker]
  const cached = asset.logo_sha256 ? "/api/v1/assets/" + asset.asset_id + "/logo?v=" + asset.logo_sha256 : ""
  const src = cached && failed !== cached ? cached : local && "/logos/" + local + ".png"
  if (!src) return <span aria-hidden className="grid size-7 shrink-0 place-items-center rounded-full bg-muted text-xs">{asset.ticker.slice(0, 2)}</span>
  return <Image src={src} width={28} height={28} alt="" unoptimized onError={() => setFailed(src)}
    className="size-7 shrink-0 rounded-full object-contain" />
}

export function Change({ quote }: Readonly<{ quote?: Quote }>) {
  if (!quote?.change_24h) return <Status>—</Status>
  const value = Number(quote.change_24h) * 100
  return <Status tone={value >= 0 ? "positive" : "negative"}>{value > 0 ? "+" : ""}{value.toFixed(2)}%</Status>
}

export function assetHref(asset: Instrument) {
  return "/assets?instrument=" + asset.id
}
