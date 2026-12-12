"use client"

import { useRef, useState } from "react"
import { cn } from "cn"
import { HugeiconsIcon } from "@hugeicons/react"
import { Tick01Icon } from "@hugeicons/core-free-icons"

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

export type ContainedSelectOption = { value: string; label: string }

export function ContainedSelect({
  label,
  placeholder = "Select an option",
  options,
  value,
  onValueChange,
  className,
}: {
  label?: string
  placeholder?: string
  options: ContainedSelectOption[]
  value?: string
  onValueChange: (value: string) => void
  className?: string
}) {
  const [open, setOpen] = useState(false)
  const [width, setWidth] = useState<number>()
  const containerRef = useRef<HTMLDivElement>(null)
  const selected = options.find((option) => option.value === value)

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
            className="flex h-7 w-full items-center justify-between gap-2 p-0 text-left text-sm outline-none"
          >
            <span className={cn("truncate", !selected && "text-muted-foreground")}>
              {selected?.label ?? placeholder}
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
                    value={option.label}
                    onSelect={() => {
                      onValueChange(option.value)
                      setOpen(false)
                    }}
                  >
                    {option.label}
                    {option.value === value ? (
                      <HugeiconsIcon
                        icon={Tick01Icon}
                        strokeWidth={2}
                        className="ml-auto size-4 shrink-0 text-primary"
                      />
                    ) : null}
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
