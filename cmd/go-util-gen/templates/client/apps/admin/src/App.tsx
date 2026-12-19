import { useEffect } from "react"

import {
  AccountSettingsPage,
  AuthProvider,
  ForbiddenPage,
  ForgotPasswordPage,
  RecoverMfaPage,
  ResetPasswordPage,
  RouteAccessProvider,
  useRouteAccess,
  ProtectedRoute,
  useAuth,
  WorkspaceProvider,
} from "@workspace/auth"
import { ToastProvider } from "@workspace/ui/components/toaster"
import { TooltipProvider } from "@workspace/ui/components/tooltip"

import { AppShell } from "./components/app-shell"
import { SignOutPage } from "./components/sign-out-page"
import { AccessControlPage } from "./pages/access-control-page"
import { ApiKeysPage } from "./pages/api-keys-page"
import { AuditLogsPage } from "./pages/audit-logs-page"
import { ObservabilityPage } from "./pages/observability-page"
import { DashboardPage } from "./pages/dashboard-page"
import { FilesPage } from "./pages/files-page"
import { UsersPage } from "./pages/users-page"
import { clientConfig, isRouteEnabled } from "./config/client-config"
import { sidebarConfig } from "./config/sidebar"
import { PUBLIC_PATHS, ROUTE_PERMISSIONS } from "./config/route-permissions"
import { useAppRoute, type AppRoute } from "./router"

const TITLES = {
  "/": "Dashboard",
  "/dashboard": "Dashboard",
  "/users": "User Management",
  "/access-control": "Access Control",
  "/audit-logs": "Audit Log",
  "/observability": "Observability",
  "/files": "Files",
  "/keys": "API Keys",
  "/settings": "Account Settings",
  "/forgot-password": "Forgot Password",
  "/reset-password": "Reset Password",
  "/recover-mfa": "Recover Account",
} as const

const PUBLIC_ROUTES = [
  "/", "/signout", "/forgot-password", "/reset-password", "/recover-mfa",
]

function isPublicRoute(route: AppRoute) {
  return PUBLIC_ROUTES.includes(route)
}

function AppRoutes() {
  const { route, navigate } = useAppRoute()
  const { status, validateSession } = useAuth()
  const { canRoute } = useRouteAccess()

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
  if (route === "/forgot-password") return <ForgotPasswordPage onBack={() => navigate("/")} />
  if (route === "/reset-password") return <ResetPasswordPage onBack={() => navigate("/")} />
  if (route === "/recover-mfa") return <RecoverMfaPage onBack={() => navigate("/")} onRecovered={() => navigate("/")} />

  let content
  if (!isRouteEnabled(route) || !canRoute(route)) {
    content = <ForbiddenPage onBack={() => navigate("/dashboard")} />
  } else if (route === "/users") {
    content = (
      <UsersPage />
    )
  } else if (route === "/access-control") {
    content = (
      <AccessControlPage />
    )
  } else if (route === "/audit-logs") {
    content = (
      <AuditLogsPage />
    )
  } else if (route === "/observability") {
    content = <ObservabilityPage />
  } else if (route === "/files") {
    content = (
      <FilesPage />
    )
  } else if (route === "/keys") {
    content = (
      <ApiKeysPage />
    )
  } else if (route === "/settings") {
    content = (
      <AccountSettingsPage
        phone={{
          defaultCountry: clientConfig.phone.defaultCountry,
          visibleCountryCount: clientConfig.phone.visibleCountryCount,
          restrictCountry: clientConfig.phone.restrictCountry,
        }}
        features={clientConfig.features}
      />
    )
  } else {
    content = <DashboardPage />
  }

  return (
    <ProtectedRoute forgotPasswordHref="/forgot-password">
      <AppShell title={TITLES[route]}>{content}</AppShell>
    </ProtectedRoute>
  )
}

export function App() {
  return (
    <ToastProvider>
      <TooltipProvider>
        <AuthProvider impersonationEnabled={clientConfig.features.impersonation !== false}>
          <RouteAccessProvider
            permissions={ROUTE_PERMISSIONS}
            publicPaths={PUBLIC_PATHS}
          >
            <WorkspaceProvider teams={sidebarConfig.teams}>
              <AppRoutes />
            </WorkspaceProvider>
          </RouteAccessProvider>
        </AuthProvider>
      </TooltipProvider>
    </ToastProvider>
  )
}
