import { notFound } from "next/navigation"
import { AssetAnalysis } from "@/components/talon/asset-analysis"
import { assets } from "@/data/mockData"

export const metadata = { title: "币种分析" }

export function generateStaticParams() {
  return assets.map(({ id }) => ({ id }))
}

interface AssetPageProps {
  readonly params: Promise<{ id: string }>
}

export default async function AssetPage({ params }: AssetPageProps) {
  const { id } = await params
  const asset = assets.find((item) => item.id === id.toLowerCase())
  if (!asset) notFound()
  return <AssetAnalysis asset={asset} />
}
