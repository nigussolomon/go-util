"use client"

import * as React from "react"
import { cn } from "cn"

import { HugeiconsIcon } from "@hugeicons/react"
import { EyeIcon, EyeOffIcon } from "@hugeicons/core-free-icons"

export type ContainedFieldProps = {
  label: string
  required?: boolean
  password?: boolean
  className?: string
} & Omit<React.ComponentProps<"input">, "className">

export function ContainedField({
  label,
  required,
  password,
  className,
  id,
  type,
  value,
  onChange,
  placeholder,
  ...props
}: ContainedFieldProps) {
  const [visible, setVisible] = React.useState(false)
  const generatedId = React.useId()
  const dummyPassword = "password123"
  const inputId = id ?? generatedId

  return (
    <div
      className={cn(
        "rounded-lg border border-border bg-background px-3 py-2 transition-colors focus-within:border-primary focus-within:ring-3 focus-within:ring-primary/15",
        className,
      )}
    >
      <label
        htmlFor={inputId}
        className="mb-1.5 flex items-center gap-1 text-xs font-semibold leading-none text-muted-foreground"
      >
        {label}
        {required ? <span className="text-destructive">*</span> : null}
      </label>
      <div className="flex items-center gap-2">
        <input
          id={inputId}
          data-slot="input"
          type={password ? (visible ? "text" : "password") : type}
          value={value}
          onChange={onChange}
          placeholder={
            password && visible
              ? dummyPassword
              : placeholder ?? (password ? "********" : undefined)
          }
          className="h-7 w-full min-w-0 border-0 bg-transparent p-0 text-sm outline-none placeholder:text-muted-foreground"
          {...props}
        />
        {password ? (
          <button
            type="button"
            onClick={() => setVisible((current) => !current)}
            aria-label={visible ? "Hide password" : "Show password"}
            className="shrink-0 text-muted-foreground transition-colors hover:text-foreground"
          >
            <HugeiconsIcon
              icon={visible ? EyeOffIcon : EyeIcon}
              strokeWidth={2}
              className="size-4"
            />
          </button>
        ) : null}
      </div>
    </div>
  )
}
