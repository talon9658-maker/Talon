"use client"

import { useState } from "react"
import { ChevronLeft, ChevronRight } from "lucide-react"
import { useApi } from "@/hooks/use-api"
import type { Page } from "@/lib/talon"
import { Button } from "@/components/ui/button"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"

interface FilterProps<T extends string = string> {
  readonly label: string
  readonly options: readonly T[]
  readonly value: T
  readonly onChange: (value: T) => void
}

export function Options<T extends string>({ label, options, value, onChange }: FilterProps<T>) {
  return (
    <div role="group" aria-label={label} className="flex max-w-full flex-wrap gap-1 rounded-lg bg-muted p-1">
      {options.map((option) => (
        <Button key={option} size="xs" variant="ghost" aria-pressed={value === option}
          className="text-muted-foreground aria-pressed:bg-background aria-pressed:text-foreground aria-pressed:shadow-xs"
          onClick={() => onChange(option)}>
          {option}
        </Button>
      ))}
    </div>
  )
}

export function FilterSelect({ label, options, value, onChange }: FilterProps) {
  return (
    <Select value={value} onValueChange={(next) => next && onChange(next)}>
      <SelectTrigger aria-label={label} size="sm"><SelectValue /></SelectTrigger>
      <SelectContent>
        {options.map((option) => <SelectItem key={option} value={option}>{option}</SelectItem>)}
      </SelectContent>
    </Select>
  )
}

const pageSize = 10

function pageControls(label: string, index: number, change: (index: number) => void, hasNext: boolean, total?: number) {
  if (!index && !hasNext) return null
  return <nav aria-label={label + "分页"} className="flex flex-wrap items-center justify-end gap-2 py-1 text-xs text-muted-foreground tabular-nums">
    {total != null && <span>共 {total} 条</span>}
    <Button type="button" size="xs" variant="outline" disabled={!index} onClick={() => change(index - 1)} title="上一页" aria-label="上一页"><ChevronLeft /></Button>
    <span aria-live="polite">{total == null ? "第 " + (index + 1) + " 页" : (index + 1) + " / " + Math.ceil(total / pageSize)}</span>
    <Button type="button" size="xs" variant="outline" disabled={!hasNext} onClick={() => change(index + 1)} title="下一页" aria-label="下一页"><ChevronRight /></Button>
  </nav>
}

type ListPosition = { filter: string, index: number }

export function useListPage<T>(label: string, items: readonly T[] = [], filter = "", saved?: ListPosition, onChange?: (page: ListPosition) => void) {
  const [page, setPage] = useState(saved ?? {filter, index: 0})
  const last = Math.max(0, Math.ceil(items.length / pageSize) - 1)
  const index = page.filter === filter ? Math.min(page.index, last) : 0
  if (page.filter !== filter || (items.length && page.index !== index)) setPage({filter, index})
  return {
    index,
    offset: index * pageSize,
    rows: items.slice(index * pageSize, (index + 1) * pageSize),
    controls: pageControls(label, index, next => {
      const position = {filter, index: next}
      setPage(position)
      onChange?.(position)
    }, index < last, items.length),
  }
}

export function useCursorPage<T>(label: string, path: string | null, interval = 0, onPageChange?: () => void) {
  const [page, setPage] = useState({path, cursors: [] as string[]})
  const cursors = page.path === path ? page.cursors : []
  if (path !== page.path) setPage({path, cursors})
  const index = cursors.length
  const params = new URLSearchParams({limit: String(pageSize)})
  if (index) params.set("cursor", cursors[index - 1])
  const source = useApi<Page<T>>(path && path + (path.includes("?") ? "&" : "?") + params, interval)
  const next = source.data?.next_cursor
  if (index && source.data && !source.data.data?.length && !next) setPage({path, cursors: cursors.slice(0, -1)})
  function change(target: number) {
    onPageChange?.()
    if (target < index) setPage({path, cursors: cursors.slice(0, target)})
    else if (next) setPage({path, cursors: [...cursors, next]})
  }
  return {...source, index, controls: pageControls(label, index, change, !!next)}
}
