"use client"

import * as React from "react"
import { cn } from "cn"

import { HugeiconsIcon } from "@hugeicons/react"
import { EyeIcon, EyeOffIcon } from "@hugeicons/core-free-icons"
import { Input } from "@workspace/ui/components/input"

export function PasswordInput({
  className,
  ...props
}: React.ComponentProps<typeof Input>) {
  const [visible, setVisible] = React.useState(false)

  return (
    <div className={cn("relative w-full", className)}>
      <Input {...props} type={visible ? "text" : "password"} className="pr-11" />
      <button
        type="button"
        onClick={() => setVisible((value) => !value)}
        aria-label={visible ? "Hide password" : "Show password"}
        className="absolute right-3 top-1/2 -translate-y-1/2 text-muted-foreground transition-colors hover:text-foreground"
      >
        <HugeiconsIcon
          icon={visible ? EyeOffIcon : EyeIcon}
          strokeWidth={2}
          className="size-4"
        />
      </button>
    </div>
  )
}
