"use client"

import * as React from "react"
import { DayPicker, getDefaultClassNames, type DayPickerProps } from "react-day-picker"
import { HugeiconsIcon } from "@hugeicons/react"
import { ArrowLeft01Icon, ArrowRight01Icon } from "@hugeicons/core-free-icons"

import { cn } from "cn"
import { buttonVariants, Button } from "@workspace/ui/components/button"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@workspace/ui/components/select"

function Calendar({
  className,
  classNames,
  showOutsideDays = true,
  captionLayout = "dropdown",
  hideNavigation = true,
  fromYear = new Date().getFullYear(),
  toYear = new Date().getFullYear() + 100,
  buttonVariant = "ghost",
  formatters,
  components,
  ...props
}: DayPickerProps & {
  buttonVariant?: React.ComponentProps<typeof Button>["variant"]
}) {
  const defaultClassNames = getDefaultClassNames()

  return (
    <DayPicker
      showOutsideDays={showOutsideDays}
      className={cn("w-full bg-background p-2", className)}
      classNames={{
        months: "relative flex w-full flex-col sm:flex-row gap-2",
        month: "flex w-full flex-col gap-2",
        month_caption: cn(
          "flex h-7 items-center justify-center px-1",
          defaultClassNames.month_caption,
        ),
        caption_label: cn(
          "font-medium select-none",
          defaultClassNames.caption_label,
        ),
        dropdown: cn("flex items-center gap-1 text-sm font-medium", defaultClassNames.dropdown),
        dropdown_root: cn("relative rounded-lg border border-border", defaultClassNames.dropdown_root),
        nav: cn("flex items-center gap-1 absolute inset-x-0 top-0", defaultClassNames.nav),
        button_previous: cn(
          buttonVariants({ variant: buttonVariant, size: "icon-sm" }),
          "size-7",
          defaultClassNames.button_previous,
        ),
        button_next: cn(
          buttonVariants({ variant: buttonVariant, size: "icon-sm" }),
          "size-7",
          defaultClassNames.button_next,
        ),
        month_grid: cn("w-full border-collapse", defaultClassNames.month_grid),
        weekdays: cn("flex", defaultClassNames.weekdays),
        weekday: cn(
          "text-muted-foreground rounded-lg flex-1 font-normal text-[0.8rem] select-none",
          defaultClassNames.weekday,
        ),
        week: cn("flex w-full mt-2", defaultClassNames.week),
        day: cn(
          "relative flex h-7 flex-1 items-center justify-center rounded-lg text-sm select-none",
          defaultClassNames.day,
        ),
        day_button: cn(
          "h-7 w-full cursor-pointer rounded-lg p-0 font-normal outline-none transition-colors hover:bg-accent hover:text-accent-foreground focus-visible:ring-2 focus-visible:ring-ring data-selected:bg-primary data-selected:text-primary-foreground",
          defaultClassNames.day_button,
        ),
        selected: cn("rounded-lg text-sm! font-medium!", defaultClassNames.selected),
        today: cn("rounded-lg bg-accent text-accent-foreground", defaultClassNames.today),
        outside: cn("text-muted-foreground opacity-50", defaultClassNames.outside),
        disabled: cn("text-muted-foreground opacity-50", defaultClassNames.disabled),
        hidden: cn("invisible", defaultClassNames.hidden),
        ...classNames,
      }}
      components={{
        Chevron: ({ orientation, ...props }) => (
          <HugeiconsIcon
            icon={orientation === "left" ? ArrowLeft01Icon : ArrowRight01Icon}
            strokeWidth={2}
            className="size-4"
            {...props}
          />
        ),
        Dropdown: ({ options = [], value, onChange, ...props }) => (
          <Select
            value={String(value)}
            onValueChange={(next) =>
              onChange?.({ target: { value: next } } as React.ChangeEvent<HTMLSelectElement>)
            }
          >
            <SelectTrigger
              size="sm"
              aria-label={(props as { "aria-label"?: string })["aria-label"]}
              className="h-7 w-auto rounded-lg border border-border bg-background px-2 text-sm"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {options.map((option) => (
                <SelectItem
                  key={option.value}
                  value={String(option.value)}
                  disabled={option.disabled}
                >
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ),
        ...components,
      }}
      formatters={formatters}
      captionLayout={captionLayout}
      hideNavigation={hideNavigation}
      fromYear={fromYear}
      toYear={toYear}
      {...props}
    />
  )
}

export { Calendar }
