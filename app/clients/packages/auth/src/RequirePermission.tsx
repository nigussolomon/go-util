import type { ReactNode } from "react"

import { useAuth } from "./context"

export function RequirePermission({
  permission,
  children,
}: {
  permission: string
  children: ReactNode
}) {
  const { status, hasPermission } = useAuth()

  if (status === "checking") {
    return (
      <div className="flex min-h-svh items-center justify-center text-sm">
        Checking permissions…
      </div>
    )
  }
  if (!hasPermission(permission)) {
    return (
      <div className="flex min-h-svh items-center justify-center p-6 text-center text-sm text-muted-foreground">
        You do not have permission to view this page.
      </div>
    )
  }
  return <>{children}</>
}
