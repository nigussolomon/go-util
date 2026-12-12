"use client"

import * as React from "react"
import { cn } from "cn"

import {
  Command,
  CommandGroup,
  CommandItem,
  CommandList,
} from "@workspace/ui/components/command"
import { HugeiconsIcon } from "@hugeicons/react"
import { Tick01Icon } from "@hugeicons/core-free-icons"
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@workspace/ui/components/popover"
import {
  DEFAULT_PHONE_COUNTRY,
  PHONE_COUNTRIES,
  countryByCode,
  phoneParts,
} from "@workspace/ui/lib/phone"

export function PhoneInput({
  value,
  onChange,
  defaultCountry = DEFAULT_PHONE_COUNTRY,
  restrictCountry = null,
  visibleCountryCount = 5,
  label = "Phone",
  className,
  id,
}: {
  value: string
  onChange: (value: string) => void
  defaultCountry?: string
  /** When set, only this country is available and the picker is hidden. */
  restrictCountry?: string | null
  visibleCountryCount?: number
  label?: string
  className?: string
  id?: string
}) {
  const [open, setOpen] = React.useState(false)
  const countries = React.useMemo(
    () =>
      restrictCountry
        ? PHONE_COUNTRIES.filter((item) => item.code === restrictCountry)
        : PHONE_COUNTRIES,
    [restrictCountry],
  )
  const activeDefault = restrictCountry ?? defaultCountry
  const parts = phoneParts(value, activeDefault)
  const [countryCode, setCountryCode] = React.useState(
    parts.country.code ?? activeDefault,
  )

  React.useEffect(() => {
    setCountryCode(phoneParts(value, activeDefault).country.code)
  }, [value, activeDefault])

  const country =
    (restrictCountry ? countryByCode(restrictCountry) : countryByCode(countryCode)) ??
    countries[0] ??
    PHONE_COUNTRIES[0]
  const dial = country.dial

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
      <div className="flex items-center gap-2">
        {restrictCountry ? (
          <span
            aria-label="Country code"
            className="flex h-7 shrink-0 items-center gap-1 text-sm"
          >
            <span>{country.flag}</span>
            <span>{country.short}</span>
            <span className="text-muted-foreground">({country.dial})</span>
          </span>
        ) : (
          <Popover open={open} onOpenChange={setOpen}>
            <PopoverTrigger asChild>
              <button
                type="button"
                aria-label="Country code"
                className="flex h-7 shrink-0 items-center gap-1 p-0 text-sm outline-none"
              >
                <span>{country.flag}</span>
                <span>{country.short}</span>
                <span className="text-muted-foreground">({country.dial})</span>
              </button>
            </PopoverTrigger>
            <PopoverContent
              align="start"
              side="bottom"
              sideOffset={12}
              alignOffset={-12}
              avoidCollisions
              className="w-56 p-0"
            >
              <Command>
                <CommandList
                  className="overflow-y-auto"
                  style={{ maxHeight: visibleCountryCount * 36 }}
                >
                  <CommandGroup>
                    {countries.map((item) => (
                      <CommandItem
                        key={item.code}
                        value={`${item.short} ${item.name} ${item.dial}`}
                        onSelect={() => {
                          setCountryCode(item.code)
                          onChange(
                            parts.national
                              ? `${countryByCode(item.code)?.dial ?? dial}${parts.national}`
                              : "",
                          )
                          setOpen(false)
                        }}
                      >
                        <span>{item.flag}</span>
                        <span>{item.short}</span>
                        <span className="text-muted-foreground">({item.dial})</span>
                        {item.code === country.code ? (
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
        )}
        <input
          id={id}
          type="tel"
          inputMode="tel"
          value={parts.national}
          placeholder="91 234 56 78"
          data-slot="input"
          className="h-7 w-full min-w-0 border-0 bg-transparent p-0 text-sm outline-none placeholder:text-muted-foreground"
          onChange={(event) =>
            onChange(`${dial}${event.target.value.replace(/[^\d]/g, "")}`)
          }
        />
      </div>
    </div>
  )
}
