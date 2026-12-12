"use client"

import { useEffect, useState } from "react"
import { cn } from "cn"
import { HugeiconsIcon } from "@hugeicons/react"
import { Calendar03Icon } from "@hugeicons/core-free-icons"

import { Button } from "./button"
import { Calendar } from "./calendar"
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "./popover"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "./select"

type TimeValue = { hour: number; minute: number; period: "AM" | "PM" }

function parseTime(value?: string): TimeValue {
  if (!value) return { hour: 9, minute: 0, period: "AM" }
  const date = new Date(value)
  const hours = date.getHours()
  return {
    hour: hours % 12 || 12,
    minute: date.getMinutes(),
    period: hours >= 12 ? "PM" : "AM",
  }
}

const HOURS = Array.from({ length: 12 }, (_, index) => index + 1)
const MINUTES = Array.from({ length: 60 }, (_, index) => index)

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
  const [time, setTime] = useState<TimeValue>(() => parseTime(value))

  useEffect(() => {
    setTime(parseTime(value))
  }, [value])

  function combine(date: Date, next: TimeValue) {
    const hours = next.hour % 12 + (next.period === "PM" ? 12 : 0)
    date.setHours(hours, next.minute, 0, 0)
    return date
  }

  function select(next?: Date) {
    if (!next) return
    const result = withTime ? combine(next, time) : next
    if (!withTime) result.setHours(0, 0, 0, 0)
    onChange(result.toISOString())
    if (!withTime) setOpen(false)
  }

  function changeTime(next: TimeValue) {
    setTime(next)
    if (selected) onChange(combine(new Date(selected), next).toISOString())
  }

  const display = value
    ? new Date(value).toLocaleString(
        undefined,
        withTime
          ? { dateStyle: "medium", timeStyle: "short" }
          : { dateStyle: "medium" },
      )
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
        <PopoverContent align="start" side="bottom" sideOffset={8} className="w-auto p-0">
          <Calendar mode="single" selected={selected} onSelect={select} autoFocus />
          {withTime ? (
            <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border p-3">
              <span className="text-sm text-muted-foreground">Time</span>
              <div className="flex items-center gap-1.5">
                <Select
                  value={String(time.hour)}
                  onValueChange={(hour) => changeTime({ ...time, hour: Number(hour) })}
                >
                  <SelectTrigger size="sm" className="w-16 rounded-lg border border-border bg-background">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {HOURS.map((hour) => (
                      <SelectItem key={hour} value={String(hour)}>
                        {hour}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <span className="text-sm text-muted-foreground">:</span>
                <Select
                  value={String(time.minute).padStart(2, "0")}
                  onValueChange={(minute) => changeTime({ ...time, minute: Number(minute) })}
                >
                  <SelectTrigger size="sm" className="w-16 rounded-lg border border-border bg-background">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {MINUTES.map((minute) => (
                      <SelectItem key={minute} value={String(minute).padStart(2, "0")}>
                        {String(minute).padStart(2, "0")}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <div className="flex items-center rounded-lg border border-border p-0.5">
                  {(["AM", "PM"] as const).map((period) => (
                    <Button
                      key={period}
                      type="button"
                      size="sm"
                      variant={time.period === period ? "default" : "ghost"}
                      className="h-7 px-2"
                      onClick={() => changeTime({ ...time, period })}
                    >
                      {period}
                    </Button>
                  ))}
                </div>
              </div>
            </div>
          ) : null}
        </PopoverContent>
      </Popover>
    </div>
  )
}
