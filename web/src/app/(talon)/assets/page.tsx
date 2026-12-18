import { Suspense } from "react"
import { AssetAnalysis } from "@/components/talon/asset-analysis"

export const metadata = { title: "币种分析" }

export default function Page() {
  return <Suspense><AssetAnalysis /></Suspense>
}
