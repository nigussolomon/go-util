import { useEffect } from "react"

import {
  AuthProvider,
  ProtectedRoute,
  RequirePermission,
  useAuth,
} from "@workspace/auth"
import { ToastProvider } from "@workspace/ui/components/toaster"
import { TooltipProvider } from "@workspace/ui/components/tooltip"

import { AppShell } from "./components/app-shell"
import { SignOutPage } from "./components/sign-out-page"
import { AccessControlPage } from "./pages/access-control-page"
import { ApiKeysPage } from "./pages/api-keys-page"
import { AuditLogsPage } from "./pages/audit-logs-page"
import { DashboardPage } from "./pages/dashboard-page"
import { FilesPage } from "./pages/files-page"
import { SettingsPage } from "./pages/settings-page"
import { UsersPage } from "./pages/users-page"
import { isRouteEnabled } from "./config/client-config"
import { useAppRoute } from "./router"

const TITLES = {
  "/": "Dashboard",
  "/dashboard": "Dashboard",
  "/users": "User Management",
  "/access-control": "Access Control",
  "/audit-logs": "Audit Log",
  "/files": "Files",
  "/api-keys": "API Keys",
  "/settings": "Account Settings",
} as const

function AppRoutes() {
  const { route, navigate } = useAppRoute()
  const { status, validateSession } = useAuth()

  useEffect(() => {
    if (status === "in" && route === "/") {
      navigate("/dashboard", true)
    }
  }, [status, route, navigate])

  // A session can expire between pages; re-check the cookie on every route
  // change and send the user back to the login page when it is no longer valid.
  useEffect(() => {
    if (status !== "in" || route === "/" || route === "/signout") return
    void validateSession()
  }, [status, route, validateSession])

  useEffect(() => {
    if (status === "out" && route !== "/" && route !== "/signout") {
      navigate("/", true)
    }
  }, [status, route, navigate])

  if (route === "/signout") {
    return <SignOutPage onSignedIn={() => navigate("/")} />
  }

  let content
  if (!isRouteEnabled(route)) {
    content = <DashboardPage />
  } else if (route === "/users") {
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
  } else if (route === "/audit-logs") {
    content = (
      <RequirePermission permission="admin.access">
        <AuditLogsPage />
      </RequirePermission>
    )
  } else if (route === "/files") {
    content = (
      <RequirePermission permission="admin.access">
        <FilesPage />
      </RequirePermission>
    )
  } else if (route === "/api-keys") {
    content = (
      <RequirePermission permission="admin.access">
        <ApiKeysPage />
      </RequirePermission>
    )
  } else if (route === "/settings") {
    content = <SettingsPage />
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
    <ToastProvider>
      <TooltipProvider>
        <AuthProvider>
          <AppRoutes />
        </AuthProvider>
      </TooltipProvider>
    </ToastProvider>
  )
}
