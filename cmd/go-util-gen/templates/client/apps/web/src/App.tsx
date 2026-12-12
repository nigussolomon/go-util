import { useEffect } from "react"

import {
  AuthProvider,
  LoginPage,
  ProtectedRoute,
  RegisterPage,
  useAuth,
  WorkspaceProvider,
} from "@workspace/auth"
import { ToastProvider } from "@workspace/ui/components/toaster"
import { TooltipProvider } from "@workspace/ui/components/tooltip"

import { AppShell } from "./components/app-shell"
import { webTeams } from "./config/sidebar"
import { SettingsPage } from "./pages/settings-page"
import { useAppRoute } from "./router"

const TITLES = {
  "/": "Dashboard",
  "/dashboard": "Dashboard",
  "/settings": "Account Settings",
  "/register": "Register",
  "/signout": "Sign out",
} as const

function Routes() {
  const { route, navigate } = useAppRoute()
  const { status, logout } = useAuth()

  useEffect(() => {
    if (status === "out" && route === "/signout") {
      void logout().then(() => navigate("/", true))
    }
    if (status === "in" && (route === "/" || route === "/register")) navigate("/settings", true)
  }, [status, route, logout, navigate])

  if (status === "out") {
    if (route === "/register") return <RegisterPage />
    return <LoginPage forgotPasswordHref="/forgot-password" />
  }

  return (
    <ProtectedRoute>
      <AppShell title={TITLES[route]}>{route === "/settings" ? <SettingsPage /> : <SettingsPage />}</AppShell>
    </ProtectedRoute>
  )
}

export function App() {
  return (
    <WorkspaceProvider teams={webTeams}>
    <ToastProvider>
      <TooltipProvider>
        <AuthProvider>
          <Routes />
        </AuthProvider>
      </TooltipProvider>
    </ToastProvider>
    </WorkspaceProvider>
  )
}
