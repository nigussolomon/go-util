import { useState } from "react"

import { Button } from "@workspace/ui/components/button"
import { useToast } from "@workspace/ui/components/toaster"
import { useAuth } from "./context"

export function ImpersonationBanner() {
  const toast = useToast()
  const { impersonating, impersonation, user, stopImpersonation } = useAuth()
  const [busy, setBusy] = useState(false)

  if (!impersonating) return null

  async function stop() {
    setBusy(true)
    try {
      const url = await stopImpersonation()
      toast.success("Impersonation stopped")
      window.location.href = url
    } catch {
      toast.error("Could not stop impersonation")
      setBusy(false)
    }
  }

  return (
    <div className="flex flex-wrap items-center justify-between gap-3 border-b border-amber-500/40 bg-amber-500/10 px-4 py-2 text-sm">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-semibold text-amber-700 dark:text-amber-400">
          Impersonating
        </span>
        <span>{user?.name ?? user?.email ?? impersonation?.targetId}</span>
        {impersonation?.portal ? (
          <span className="text-muted-foreground">· {impersonation.portal}</span>
        ) : null}
        {impersonation?.expiresAt ? (
          <span className="text-muted-foreground">
            · until {new Date(impersonation.expiresAt).toLocaleTimeString()}
          </span>
        ) : null}
      </div>
      <Button variant="outline" size="sm" onClick={stop} disabled={busy}>
        {busy ? "Stopping…" : "Stop impersonating"}
      </Button>
    </div>
  )
}
