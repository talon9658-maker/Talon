import { Suspense } from "react"
import { AssetAnalysis } from "@/components/talon/asset-analysis"

export const metadata = { title: "币种分析" }

export function generateStaticParams() {
  return ["btc", "eth", "sol", "bnb", "xrp"].map((id) => ({ id }))
}

export default async function Page({ params }: Readonly<{ params: Promise<{ id: string }> }>) {
  const { id } = await params
  return <Suspense><AssetAnalysis ticker={id.toUpperCase()} /></Suspense>
}
