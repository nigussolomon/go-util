import { Button } from "@workspace/ui/components/button"

export function ForbiddenPage({
  backLabel = "Back to dashboard",
  onBack,
}: {
  backLabel?: string
  onBack: () => void
}) {
  return (
    <div className="flex min-h-[60vh] flex-col items-center justify-center gap-4 p-8 text-center">
      <div className="text-4xl font-semibold tracking-tight text-muted-foreground">403</div>
      <div className="space-y-1">
        <h1 className="text-xl font-semibold">Access denied</h1>
        <p className="text-sm text-muted-foreground">
          You do not have permission to view this page.
        </p>
      </div>
      <Button onClick={onBack}>{backLabel}</Button>
    </div>
  )
}
