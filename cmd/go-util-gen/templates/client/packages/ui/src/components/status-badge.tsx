import type { ReactNode } from "react"
import { cn } from "cn"

export type StatusTone =
  | "neutral"
  | "success"
  | "warning"
  | "danger"
  | "info"

export type StatusVariant = {
  /** Human-readable text shown instead of the raw value. */
  label?: string
  tone?: StatusTone
  icon?: ReactNode
}

const toneClass: Record<StatusTone, string> = {
  neutral: "bg-muted text-muted-foreground",
  success: "bg-emerald-500/10 text-emerald-700 dark:text-emerald-400",
  warning: "bg-amber-500/10 text-amber-700 dark:text-amber-400",
  danger: "bg-destructive/10 text-destructive",
  info: "bg-blue-500/10 text-blue-700 dark:text-blue-400",
}

export function StatusBadge({
  value,
  variants,
  label,
  tone = "neutral",
  icon,
  className,
}: {
  value?: string
  variants?: Record<string, StatusVariant>
  label?: string
  tone?: StatusTone
  icon?: ReactNode
  className?: string
}) {
  const variant = value !== undefined ? variants?.[value] : undefined
  const resolvedTone = variant?.tone ?? tone
  const resolvedLabel = variant?.label ?? label ?? value ?? ""
  const resolvedIcon = variant?.icon ?? icon

  return (
    <span
      className={cn(
        "inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-xs font-medium whitespace-nowrap",
        toneClass[resolvedTone],
        className,
      )}
    >
      {resolvedIcon ? (
        <span className="inline-flex [&>svg]:size-3">{resolvedIcon}</span>
      ) : null}
      {resolvedLabel}
    </span>
  )
}
