"use client"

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
