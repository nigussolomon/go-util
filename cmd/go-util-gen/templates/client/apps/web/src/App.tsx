import { useEffect } from "react"

import {
  AccountSettingsPage,
  AuthProvider,
  ForgotPasswordPage,
  RecoverMfaPage,
  ResetPasswordPage,
  LoginPage,
  ProtectedRoute,
  RegisterPage,
  RouteAccessProvider,
  useAuth,
  WorkspaceProvider,
  ForbiddenPage,
  useRouteAccess,
} from "@workspace/auth"
import { ToastProvider } from "@workspace/ui/components/toaster"
import { TooltipProvider } from "@workspace/ui/components/tooltip"

import { AppShell } from "./components/app-shell"
import { webTeams } from "./config/sidebar"
import { PUBLIC_PATHS, ROUTE_PERMISSIONS } from "./config/route-permissions"
import { clientConfig } from "./config/client-config"
import { useAppRoute } from "./router"

const TITLES = {
  "/": "Dashboard",
  "/dashboard": "Dashboard",
  "/settings": "Account Settings",
  "/register": "Register",
  "/forgot-password": "Forgot Password",
  "/reset-password": "Reset Password",
  "/recover-mfa": "Recover Account",
  "/signout": "Sign out",
} as const

function Routes() {
  const { route, navigate } = useAppRoute()
  const { canRoute } = useRouteAccess()
  const { status, logout } = useAuth()

  useEffect(() => {
    if (status === "in" && route === "/signout") {
      void logout().then(() => navigate("/", true))
    }
    if (status === "in" && (route === "/" || route === "/register")) navigate("/settings", true)
  }, [status, route, logout, navigate])

  if (!canRoute(route)) {
    return <ForbiddenPage onBack={() => navigate("/")} />
  }

  if (status === "out") {
    if (route === "/forgot-password") return <ForgotPasswordPage onBack={() => navigate("/")} />
    if (route === "/reset-password") return <ResetPasswordPage onBack={() => navigate("/")} />
    if (route === "/recover-mfa") return <RecoverMfaPage onBack={() => navigate("/")} onRecovered={() => navigate("/")} />
    if (route === "/register") return <RegisterPage />
    return <LoginPage forgotPasswordHref="/forgot-password" />
  }

  return (
    <ProtectedRoute>
      <AppShell title={TITLES[route]}>
        <AccountSettingsPage
          phone={{
            defaultCountry: clientConfig.phone.defaultCountry,
            visibleCountryCount: clientConfig.phone.visibleCountryCount,
            restrictCountry: clientConfig.phone.restrictCountry,
          }}
          features={clientConfig.features}
        />
      </AppShell>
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
            <WorkspaceProvider teams={webTeams}>
              <Routes />
            </WorkspaceProvider>
          </RouteAccessProvider>
        </AuthProvider>
      </TooltipProvider>
    </ToastProvider>
  )
}
