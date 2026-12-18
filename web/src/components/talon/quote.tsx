import Image from "next/image"
import type { Asset } from "@/data/mockData"
import { Status } from "./desk"

export interface QuoteProps {
  readonly asset: Asset
}

export function Coin({ asset }: QuoteProps) {
  if (!asset.logo) {
    return <span className="grid size-7 place-items-center rounded-full bg-muted font-medium">X</span>
  }
  return <Image src={asset.logo} width={28} height={28} alt="" className="size-7 shrink-0 rounded-full" />
}

export function Change({ asset }: QuoteProps) {
  return <Status tone={asset.rising ? "positive" : "negative"}>{asset.change}</Status>
}
