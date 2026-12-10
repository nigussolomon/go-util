"use client"

import * as React from "react"
import { cn } from "cn"

import { Button } from "@workspace/ui/components/button"
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@workspace/ui/components/command"
import { Input } from "@workspace/ui/components/input"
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
  className,
  id,
}: {
  value: string
  onChange: (value: string) => void
  defaultCountry?: string
  className?: string
  id?: string
}) {
  const [open, setOpen] = React.useState(false)
  const parts = phoneParts(value, defaultCountry)
  const [countryCode, setCountryCode] = React.useState(
    parts.country.code ?? defaultCountry,
  )

  React.useEffect(() => {
    setCountryCode(phoneParts(value, defaultCountry).country.code)
  }, [value, defaultCountry])

  const country = countryByCode(countryCode) ?? PHONE_COUNTRIES[0]
  const dial = country.dial

  return (
    <div className={cn("flex gap-2", className)}>
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          <Button
            variant="outline"
            role="combobox"
            aria-expanded={open}
            aria-label="Country code"
            className="w-32 justify-between gap-1 px-2 font-normal"
          >
            <span className="flex items-center gap-1">
              <span>{country.flag}</span>
              <span className="font-medium">{country.short}</span>
              <span className="text-muted-foreground">{country.dial}</span>
            </span>
          </Button>
        </PopoverTrigger>
        <PopoverContent className="w-64 p-0" align="start">
          <Command>
            <CommandInput placeholder="Search country or code…" />
            <CommandList className="max-h-56 overflow-y-auto">
              <CommandEmpty>No country found.</CommandEmpty>
              <CommandGroup>
                {PHONE_COUNTRIES.map((item) => (
                  <CommandItem
                    key={item.code}
                    value={`${item.short} ${item.name} ${item.dial}`}
                    onSelect={() => {
                      setCountryCode(item.code)
                      onChange(parts.national ? `${item.dial}${parts.national}` : "")
                      setOpen(false)
                    }}
                  >
                    <span>{item.flag}</span>
                    <span className="font-medium">{item.short}</span>
                    <span className="ml-auto text-muted-foreground">{item.dial}</span>
                  </CommandItem>
                ))}
              </CommandGroup>
            </CommandList>
          </Command>
        </PopoverContent>
      </Popover>
      <Input
        id={id}
        type="tel"
        inputMode="tel"
        value={parts.national}
        placeholder="91 234 56 78"
        onChange={(event) =>
          onChange(`${dial}${event.target.value.replace(/[^\d]/g, "")}`)
        }
        className="flex-1"
      />
    </div>
  )
}
