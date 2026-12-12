"use client"

import { useState } from "react"
import { cn } from "cn"
import { HugeiconsIcon } from "@hugeicons/react"
import { Calendar03Icon } from "@hugeicons/core-free-icons"

import { formatDate, formatDateTime } from "@workspace/ui/lib/format"
import { Calendar } from "./calendar"
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "./popover"

export function DatePicker({
  label,
  value,
  onChange,
  placeholder = "Select a date",
  withTime = false,
  className,
}: {
  label?: string
  value?: string
  onChange: (value: string) => void
  placeholder?: string
  withTime?: boolean
  className?: string
}) {
  const [open, setOpen] = useState(false)
  const selected = value ? new Date(value) : undefined
  const initialTime = selected
    ? `${String(selected.getHours()).padStart(2, "0")}:${String(selected.getMinutes()).padStart(2, "0")}`
    : "09:00"
  const [time, setTime] = useState(initialTime)

  function select(next?: Date) {
    if (!next) return
    if (withTime) {
      const [hours, minutes] = time.split(":").map(Number)
      next.setHours(hours || 0, minutes || 0, 0, 0)
    } else {
      next.setHours(0, 0, 0, 0)
    }
    onChange(next.toISOString())
    if (!withTime) setOpen(false)
  }

  function changeTime(next: string) {
    setTime(next)
    if (selected && withTime) {
      const [hours, minutes] = next.split(":").map(Number)
      const updated = new Date(selected)
      updated.setHours(hours || 0, minutes || 0, 0, 0)
      onChange(updated.toISOString())
    }
  }

  const display = value
    ? withTime
      ? formatDateTime(value)
      : formatDate(value)
    : placeholder

  return (
    <div
      className={cn(
        "rounded-lg border border-border bg-background px-3 py-2 transition-colors focus-within:border-primary focus-within:ring-3 focus-within:ring-primary/15",
        className,
      )}
    >
      {label ? (
        <span className="mb-1.5 block text-xs font-semibold leading-none text-muted-foreground">
          {label}
        </span>
      ) : null}
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          <button
            type="button"
            className="flex h-7 w-full items-center justify-between gap-2 p-0 text-left text-sm outline-none"
          >
            <span className={cn("truncate", !value && "text-muted-foreground")}>
              {display}
            </span>
            <HugeiconsIcon
              icon={Calendar03Icon}
              strokeWidth={2}
              className="size-4 shrink-0 text-muted-foreground"
            />
          </button>
        </PopoverTrigger>
        <PopoverContent align="start" className="w-auto p-0">
          <Calendar mode="single" selected={selected} onSelect={select} autoFocus />
          {withTime ? (
            <div className="flex items-center justify-between gap-3 border-t border-border p-3">
              <span className="text-sm text-muted-foreground">Time</span>
              <input
                type="time"
                value={time}
                onChange={(event) => changeTime(event.target.value)}
                className="h-8 rounded-lg border border-border bg-background px-2 text-sm outline-none"
              />
            </div>
          ) : null}
        </PopoverContent>
      </Popover>
    </div>
  )
}
