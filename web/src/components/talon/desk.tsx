import type { ReactNode } from "react"
import { Badge } from "@/components/ui/badge"
import { Card } from "@/components/ui/card"
import { cn } from "@/lib/utils"

export const gain = "text-emerald-600 dark:text-emerald-400"
export const loss = "text-rose-600 dark:text-rose-400"
export const split = "grid grid-cols-1 gap-4 xl:grid-cols-[minmax(0,2fr)_minmax(300px,1fr)]"

interface HeadingProps {
  readonly title: string
  readonly note: string
  readonly action?: ReactNode
  readonly tag?: string
  readonly eyebrow?: string
}

export function Heading({ title, note, action, tag, eyebrow }: HeadingProps) {
  return (
    <div className="flex flex-wrap items-end justify-between gap-3 pb-1">
      <div className="space-y-1.5">
        {eyebrow && <p className="text-xs text-muted-foreground">{eyebrow}</p>}
        <h1 className="text-[22px] leading-tight font-semibold">{title}</h1>
        <p className="text-xs leading-5 text-muted-foreground">{note}</p>
      </div>
      {action ?? (tag && <Badge variant="outline" className="text-muted-foreground">{tag}</Badge>)}
    </div>
  )
}

interface PanelProps {
  readonly title: ReactNode
  readonly note?: ReactNode
  readonly action?: ReactNode
  readonly children: ReactNode
  readonly className?: string
}

export function Panel({ title, note, action, children, className }: PanelProps) {
  return (
    <Card className={cn("min-w-0 rounded-lg px-4 ring-border", className)}>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="font-semibold">{title}</h2>
          {note && <p className="mt-1 text-xs leading-5 text-muted-foreground">{note}</p>}
        </div>
        {action}
      </div>
      {children}
    </Card>
  )
}

interface MetricsProps {
  readonly items: readonly (readonly [string, ReactNode, string?])[]
}

export function Metrics({ items }: MetricsProps) {
  return (
    <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
      {items.map(([label, value, unit]) => (
        <Card key={label} className="min-w-0 gap-1.5 rounded-lg px-4 ring-border">
          <span className="text-xs text-muted-foreground">{label}</span>
          <strong className="text-lg font-semibold tabular-nums">
            {value} <small className="text-xs font-normal text-muted-foreground">{unit}</small>
          </strong>
        </Card>
      ))}
    </div>
  )
}

export function Evidence({ items }: MetricsProps) {
  return (
    <dl className="divide-y text-[13px] tabular-nums">
      {items.map(([label, value]) => (
        <div key={label} className="flex justify-between gap-4 py-3">
          <dt className="shrink-0 text-muted-foreground">{label}</dt>
          <dd className="min-w-0 text-right font-medium wrap-anywhere">{value}</dd>
        </div>
      ))}
    </dl>
  )
}

interface StatusProps {
  readonly children: ReactNode
  readonly tone?: "positive" | "negative" | "warning" | "neutral"
}

export function Status({ children, tone = "neutral" }: StatusProps) {
  return (
    <Badge variant="secondary" className={cn("rounded-md font-medium tabular-nums",
      tone === "positive" && "bg-emerald-500/10 text-emerald-600 dark:text-emerald-400",
      tone === "negative" && "bg-rose-500/10 text-rose-600 dark:text-rose-400",
      tone === "warning" && "bg-amber-500/10 text-amber-700 dark:text-amber-400",
    )}>{children}</Badge>
  )
}

interface LoadStateProps {
  readonly source: { loading: boolean, error?: string, refresh: () => void }
  readonly empty?: ReactNode
}

export function LoadState({ source, empty }: LoadStateProps) {
  if (!source.loading && !source.error && !empty) return null
  return <div role="status" className="py-3 text-sm text-muted-foreground">
    {source.loading ? "加载中…" : source.error ?? empty}
    {source.error && <button type="button" className="ml-3 underline" onClick={source.refresh}>重试</button>}
  </div>
}
