"use client"

import { Button } from "@workspace/ui/components/button"

export function ForbiddenPage({ onBack }: { onBack?: () => void }) {
  return (
    <div className="flex min-h-96 flex-col items-center justify-center gap-3 text-center">
      <h2 className="text-lg font-semibold">Access denied</h2>
      <p className="max-w-sm text-sm text-muted-foreground">
        You do not have permission to view this page.
      </p>
      <Button variant="outline" onClick={() => onBack?.()}>
        Back to dashboard
      </Button>
    </div>
  )
}
