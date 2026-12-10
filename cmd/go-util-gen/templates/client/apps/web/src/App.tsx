import { useEffect } from "react"

import { AuthProvider, ProtectedRoute, useAuth } from "@workspace/auth"
import { TooltipProvider } from "@workspace/ui/components/tooltip"

import { DashboardPage } from "./pages/dashboard-page"
import { SignOutPage } from "./components/sign-out-page"
import { useAppRoute } from "./router"

function AppRoutes() {
  const { route, navigate } = useAppRoute()
  const { status } = useAuth()

  useEffect(() => {
    if (status === "in" && route === "/") {
      navigate("/dashboard", true)
    }
  }, [status, route, navigate])

  if (route === "/signout") {
    return <SignOutPage onSignedIn={() => navigate("/")} />
  }

  return (
    <ProtectedRoute>
      <DashboardPage onSignOut={() => navigate("/signout")} />
    </ProtectedRoute>
  )
}

export function App() {
  return (
    <TooltipProvider>
      <AuthProvider>
        <AppRoutes />
      </AuthProvider>
    </TooltipProvider>
  )
}
