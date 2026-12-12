"use client"

import * as React from "react"
import { cn } from "cn"
import { HugeiconsIcon } from "@hugeicons/react"
import {
  Alert02Icon,
  Cancel01Icon,
  InformationCircleIcon,
  Tick01Icon,
} from "@hugeicons/core-free-icons"

type ToastVariant = "default" | "success" | "error" | "info"

type ToastInput = {
  title: string
  description?: string
  variant?: ToastVariant
}

type Toast = ToastInput & { id: number }

type ToastContextValue = {
  toast: (input: ToastInput) => void
  success: (title: string, description?: string) => void
  error: (title: string, description?: string) => void
}

const ToastContext = React.createContext<ToastContextValue | null>(null)

const ICONS = {
  default: InformationCircleIcon,
  success: Tick01Icon,
  error: Cancel01Icon,
  info: InformationCircleIcon,
}

export function ToastProvider({ children }: { children: React.ReactNode }) {
  const [toasts, setToasts] = React.useState<Toast[]>([])

  const toast = React.useCallback((input: ToastInput) => {
    const id = Date.now() + Math.floor(Math.random() * 1000)
    setToasts((current) => [...current, { ...input, id }])
    window.setTimeout(() => {
      setToasts((current) => current.filter((item) => item.id !== id))
    }, 4500)
  }, [])

  const value = React.useMemo<ToastContextValue>(
    () => ({
      toast,
      success: (title, description) => toast({ title, description, variant: "success" }),
      error: (title, description) => toast({ title, description, variant: "error" }),
    }),
    [toast],
  )

  return (
    <ToastContext.Provider value={value}>
      {children}
      <div className="pointer-events-none fixed right-4 bottom-4 z-50 flex w-full max-w-sm flex-col gap-2">
        {toasts.map((item) => {
          const variant = item.variant ?? "default"
          return (
            <div
              key={item.id}
              role="status"
              className={cn(
                "pointer-events-auto flex items-start gap-3 rounded-lg border border-border bg-background p-3 shadow-lg",
                variant === "success" && "border-primary/30",
                variant === "error" && "border-destructive/40",
              )}
            >
              <HugeiconsIcon
                icon={variant === "error" ? Alert02Icon : ICONS[variant]}
                strokeWidth={2}
                className={cn(
                  "mt-0.5 size-4 shrink-0 text-muted-foreground",
                  variant === "success" && "text-primary",
                  variant === "error" && "text-destructive",
                )}
              />
              <div className="min-w-0 flex-1">
                <p className="text-sm font-medium">{item.title}</p>
                {item.description ? (
                  <p className="mt-0.5 text-xs text-muted-foreground">{item.description}</p>
                ) : null}
              </div>
              <button
                type="button"
                aria-label="Dismiss notification"
                onClick={() =>
                  setToasts((current) => current.filter((entry) => entry.id !== item.id))
                }
                className="text-muted-foreground outline-none hover:text-foreground"
              >
                <HugeiconsIcon icon={Cancel01Icon} strokeWidth={2} className="size-4" />
              </button>
            </div>
          )
        })}
      </div>
    </ToastContext.Provider>
  )
}

export function useToast() {
  const value = React.useContext(ToastContext)
  if (!value) throw new Error("useToast must be used inside ToastProvider")
  return value
}
