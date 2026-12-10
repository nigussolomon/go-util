import { useEffect } from "react"

import {
  AuthProvider,
  ProtectedRoute,
  RequirePermission,
  useAuth,
} from "@workspace/auth"
import { TooltipProvider } from "@workspace/ui/components/tooltip"

import { AppShell } from "./components/app-shell"
import { SignOutPage } from "./components/sign-out-page"
import { AccessControlPage } from "./pages/access-control-page"
import { DashboardPage } from "./pages/dashboard-page"
import { UsersPage } from "./pages/users-page"
import { useAppRoute } from "./router"

const TITLES = {
  "/": "Dashboard",
  "/dashboard": "Dashboard",
  "/users": "User Management",
  "/access-control": "Access Control",
} as const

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

  let content
  if (route === "/users") {
    content = (
      <RequirePermission permission="admin.access">
        <UsersPage />
      </RequirePermission>
    )
  } else if (route === "/access-control") {
    content = (
      <RequirePermission permission="admin.access">
        <AccessControlPage />
      </RequirePermission>
    )
  } else {
    content = <DashboardPage />
  }

  return (
    <ProtectedRoute>
      <AppShell title={TITLES[route]}>{content}</AppShell>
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
