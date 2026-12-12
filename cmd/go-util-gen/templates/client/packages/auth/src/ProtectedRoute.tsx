import type { ReactNode } from "react"
import { useAuth } from "./context"
import { LoginPage } from "./LoginPage"

export function ProtectedRoute({
  children,
  forgotPasswordHref,
}: {
  children: ReactNode
  forgotPasswordHref?: string
}) {
  const { status } = useAuth()
  if (status === "checking") {
    return <div className="flex min-h-svh items-center justify-center text-sm">Checking session…</div>
  }
  if (status === "out") return <LoginPage forgotPasswordHref={forgotPasswordHref} />
  return <>{children}</>
}
