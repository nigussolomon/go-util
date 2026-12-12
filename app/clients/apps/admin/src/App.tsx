import { useEffect } from "react"

import {
  AuthProvider,
  useCan,
  ImpersonationBanner,
  ProtectedRoute,
  RequirePermission,
  useAuth,
} from "@workspace/auth"
import { ToastProvider } from "@workspace/ui/components/toaster"
import { TooltipProvider } from "@workspace/ui/components/tooltip"

import { AppShell } from "./components/app-shell"
import { WorkspaceProvider } from "./components/workspace-provider"
import { SignOutPage } from "./components/sign-out-page"
import { AccessControlPage } from "./pages/access-control-page"
import { ApiKeysPage } from "./pages/api-keys-page"
import { AuditLogsPage } from "./pages/audit-logs-page"
import { DashboardPage } from "./pages/dashboard-page"
import { ForgotPasswordPage } from "./pages/forgot-password-page"
import { RecoverMfaPage } from "./pages/recover-mfa-page"
import { ResetPasswordPage } from "./pages/reset-password-page"
import { FilesPage } from "./pages/files-page"
import { ForbiddenPage } from "./pages/forbidden-page"
import { SettingsPage } from "./pages/settings-page"
import { UsersPage } from "./pages/users-page"
import { isRouteEnabled } from "./config/client-config"
import { useAppRoute, type AppRoute } from "./router"

const TITLES = {
  "/": "Dashboard",
  "/dashboard": "Dashboard",
  "/users": "User Management",
  "/access-control": "Access Control",
  "/audit-logs": "Audit Log",
  "/files": "Files",
  "/keys": "API Keys",
  "/settings": "Account Settings",
  "/forgot-password": "Forgot Password",
  "/reset-password": "Reset Password",
  "/recover-mfa": "Recover Account",
} as const

const PAGE_PERMISSIONS: Partial<Record<AppRoute, string>> = {
  "/users": "users.read",
  "/access-control": "accessControl.read",
  "/audit-logs": "audit.read",
  "/files": "files.read",
  "/keys": "admin.access",
}

const PUBLIC_ROUTES = [
  "/", "/signout", "/forgot-password", "/reset-password", "/recover-mfa",
]

function isPublicRoute(route: AppRoute) {
  return PUBLIC_ROUTES.includes(route)
}

function AppRoutes() {
  const { route, navigate } = useAppRoute()
  const { status, validateSession } = useAuth()
  const canPage = useCan(PAGE_PERMISSIONS[route] ?? "admin.access")

  useEffect(() => {
    if (status === "in" && route === "/") {
      navigate("/dashboard", true)
    }
  }, [status, route, navigate])

  // A session can expire between pages; re-check the cookie on every route
  // change and send the user back to the login page when it is no longer valid.
  useEffect(() => {
    if (status !== "in" || isPublicRoute(route)) return
    void validateSession()
  }, [status, route, validateSession])

  useEffect(() => {
    if (status === "out" && !isPublicRoute(route)) {
      navigate("/", true)
    }
  }, [status, route, navigate])

  if (route === "/signout") {
    return <SignOutPage onSignedIn={() => navigate("/")} />
  }
  if (route === "/forgot-password") return <ForgotPasswordPage />
  if (route === "/reset-password") return <ResetPasswordPage />
  if (route === "/recover-mfa") return <RecoverMfaPage />

  let content
  if (!isRouteEnabled(route) || !canPage) {
    content = <ForbiddenPage />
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
  } else if (route === "/keys") {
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
    <>
      <ImpersonationBanner />
      <ProtectedRoute forgotPasswordHref="/forgot-password">
        <AppShell title={TITLES[route]}>{content}</AppShell>
      </ProtectedRoute>
    </>
  )
}

export function App() {
  return (
    <WorkspaceProvider>
    <ToastProvider>
      <TooltipProvider>
        <AuthProvider>
          <AppRoutes />
        </AuthProvider>
      </TooltipProvider>
    </ToastProvider>
    </WorkspaceProvider>
  )
}
