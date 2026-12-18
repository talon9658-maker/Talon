import Image from "next/image"
import type { Instrument, Quote } from "@/hooks/use-market"
import { Status } from "./desk"

const logos: Record<string, string> = { BTC: "bitcoin-com", ETH: "ethereum-org", SOL: "solana-com", BNB: "bnbchain-org" }
export interface QuoteProps { readonly asset: Instrument }

export function Coin({ asset }: QuoteProps) {
  const logo = logos[asset.ticker]
  if (!logo) return <span className="grid size-7 shrink-0 place-items-center rounded-full bg-muted text-xs">{asset.ticker.slice(0, 2)}</span>
  return <Image src={"/logos/" + logo + ".png"} width={28} height={28} alt="" className="size-7 shrink-0 rounded-full" />
}

export function Change({ quote }: Readonly<{ quote?: Quote }>) {
  if (!quote?.change_24h) return <Status>—</Status>
  const value = Number(quote.change_24h) * 100
  return <Status tone={value >= 0 ? "positive" : "negative"}>{value > 0 ? "+" : ""}{value.toFixed(2)}%</Status>
}

export function assetHref(asset: Instrument) {
  return "/assets?instrument=" + asset.id
}
