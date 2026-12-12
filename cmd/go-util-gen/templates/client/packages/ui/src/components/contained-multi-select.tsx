"use client"

import { useRef, useState } from "react"
import { cn } from "cn"
import { HugeiconsIcon } from "@hugeicons/react"
import { Cancel01Icon } from "@hugeicons/core-free-icons"

import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@workspace/ui/components/command"
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@workspace/ui/components/popover"

export type ContainedMultiSelectOption = {
  value: string
  label: string
  description?: string
}

export function ContainedMultiSelect({
  label,
  placeholder = "Select options",
  options,
  value = [],
  onValueChange,
  className,
}: {
  label?: string
  placeholder?: string
  options: ContainedMultiSelectOption[]
  value?: string[]
  onValueChange: (value: string[]) => void
  className?: string
}) {
  const [open, setOpen] = useState(false)
  const [width, setWidth] = useState<number>()
  const containerRef = useRef<HTMLDivElement>(null)
  const selected = options.filter((option) => value.includes(option.value))

  function toggle(current: string) {
    onValueChange(
      value.includes(current)
        ? value.filter((item) => item !== current)
        : [...value, current],
    )
  }

  return (
    <div
      ref={containerRef}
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
      <Popover
        open={open}
        onOpenChange={(next) => {
          if (next) setWidth(containerRef.current?.getBoundingClientRect().width)
          setOpen(next)
        }}
      >
        <PopoverTrigger asChild>
          <button
            type="button"
            role="combobox"
            aria-expanded={open}
            className="flex min-h-7 w-full items-center justify-between gap-2 p-0 text-left text-sm outline-none"
          >
            <span className="flex min-w-0 flex-wrap items-center gap-1">
              {selected.length === 0 ? (
                <span className="text-muted-foreground">{placeholder}</span>
              ) : (
                selected.map((option) => (
                  <span
                    key={option.value}
                    className="inline-flex items-center gap-1 rounded-lg bg-muted px-2 py-0.5 text-xs font-medium"
                  >
                    {option.label}
                    <span
                      role="button"
                      tabIndex={-1}
                      aria-label={`Remove ${option.label}`}
                      onClick={(event) => {
                        event.preventDefault()
                        event.stopPropagation()
                        toggle(option.value)
                      }}
                      className="cursor-pointer text-muted-foreground hover:text-foreground"
                    >
                      <HugeiconsIcon icon={Cancel01Icon} strokeWidth={2} className="size-3" />
                    </span>
                  </span>
                ))
              )}
            </span>
            <svg
              viewBox="0 0 24 24"
              className="size-4 shrink-0 text-muted-foreground"
              fill="none"
              stroke="currentColor"
              strokeWidth="2"
            >
              <path d="m6 9 6 6 6-6" />
            </svg>
          </button>
        </PopoverTrigger>
        <PopoverContent
          align="start"
          alignOffset={-12}
          side="bottom"
          sideOffset={12}
          avoidCollisions
          collisionPadding={8}
          style={{ width }}
          className="p-0"
        >
          <Command>
            {options.length > 8 ? <CommandInput placeholder="Search…" /> : null}
            <CommandList className="max-h-64 overflow-y-auto">
              <CommandEmpty>Nothing available</CommandEmpty>
              <CommandGroup>
                {options.map((option) => (
                  <CommandItem
                    key={option.value}
                    value={`${option.label} ${option.description ?? ""}`}
                    data-checked={value.includes(option.value) ? "true" : undefined}
                    onSelect={() => toggle(option.value)}
                  >
                    <span className="flex min-w-0 flex-col">
                      <span className="truncate">{option.label}</span>
                      {option.description ? (
                        <span className="truncate text-xs font-normal text-muted-foreground">
                          {option.description}
                        </span>
                      ) : null}
                    </span>
                  </CommandItem>
                ))}
              </CommandGroup>
            </CommandList>
          </Command>
        </PopoverContent>
      </Popover>
    </div>
  )
}
