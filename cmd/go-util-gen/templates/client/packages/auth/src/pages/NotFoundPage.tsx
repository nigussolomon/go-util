import { Button } from "@workspace/ui/components/button"

export function NotFoundPage({
  title = "Page not found",
  description = "The page you are looking for does not exist or has been moved.",
  backLabel = "Go home",
  onBack,
}: {
  title?: string
  description?: string
  backLabel?: string
  onBack: () => void
}) {
  return (
    <div className="flex min-h-[60vh] flex-col items-center justify-center gap-4 p-8 text-center">
      <div className="text-4xl font-semibold tracking-tight text-muted-foreground">404</div>
      <div className="space-y-1">
        <h1 className="text-xl font-semibold">{title}</h1>
        <p className="text-sm text-muted-foreground">{description}</p>
      </div>
      <Button onClick={onBack}>{backLabel}</Button>
    </div>
  )
}
