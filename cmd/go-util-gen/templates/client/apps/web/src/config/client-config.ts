import { configureFormatters } from "@workspace/ui/lib/format"

import rawConfig from "../../../../client.config.json"

/** Shape of the root client.config.json. Values are dummy defaults meant to be
 * edited without touching component code. */
export type ClientConfig = {
  app: {
    name: string
    tagline: string
    version: string
    supportUrl: string
    docsUrl: string
  }
  workspaces: Array<{
    id: string
    name: string
    description: string
    plan: string
    logo: string
    logoUrl: string | null
    accentColor: string
  }>
  formatting: {
    locale: string
    currency: string
    timeZone: string
  }
  theme: {
    defaultTheme: "light" | "dark" | "system"
    storageKey: string
    primaryColor: string
    radius: string
    themeToggleShortcut: string
  }
  navigation: Array<{
    label: string
    items: Array<{ title: string; url: string; icon: string }>
  }>
  login: {
    title: string
    subtitle: string
    emailPlaceholder: string
    passwordPlaceholder: string
    forgotPasswordUrl: string
  }
  userMenu: {
    showThemeToggle: boolean
    showLogout: boolean
    logoutUrl: string
  }
  table: {
    defaultPageSize: number
    pageSizeOptions: number[]
    emptyMessage: string
    loadingMessage: string
  }
  phone: {
    defaultCountry: string
    visibleCountryCount: number
    /** Set to a country code (e.g. "ET") to show only that country. */
    restrictCountry: string | null
  }
  statusBadges: Record<string, { label: string; tone: string }>
  features: Record<string, boolean>
}

export const clientConfig = rawConfig as ClientConfig

const ROUTE_FEATURES: Record<string, keyof ClientConfig["features"]> = {
  "/users": "userManagement",
  "/access-control": "accessControl",
  "/api-keys": "accessControl",
  "/audit-logs": "auditLog",
  "/files": "fileUpload",
}

/** Feature flags can hide an admin area without touching routes or pages. */
export function isRouteEnabled(route: string) {
  const feature = ROUTE_FEATURES[route]
  return feature ? clientConfig.features[feature] !== false : true
}

/** Apply the theme values from the root config to the document. Call once
 * before rendering so the generated client picks up brand changes. */
export function applyClientConfig() {
  if (typeof document === "undefined") return
  const root = document.documentElement
  root.style.setProperty("--primary", clientConfig.theme.primaryColor)
  root.style.setProperty("--sidebar-primary", clientConfig.theme.primaryColor)
  root.style.setProperty("--radius", clientConfig.theme.radius)
  configureFormatters(clientConfig.formatting)
}
