import { configureFormatters } from "@workspace/ui/lib/format"

import rawConfig from "../../../../client.config.json"
import rawPortal from "../../portal.config.json"

/** Shape of the root client.config.json — shared by every portal. */
export type ClientConfig = {
  app: {
    name: string
    tagline: string
    version: string
    supportUrl: string
    docsUrl: string
  }
  portals: Array<{
    id: string
    name: string
    url: string
    permission: string
    roleTypes: string[]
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

/** Shape of a portal's own config — menus, workspaces and page permissions. */
export type PortalConfig = {
  id: string
  name: string
  url: string
  workspaces: Array<{
    id: string
    name: string
    description: string
    plan: string
    logo: string
    logoUrl: string | null
    accentColor: string
  }>
  navigation: Array<{
    label: string
    items: Array<{
      title: string
      url: string
      icon: string
      external?: boolean
      workspaces?: string[]
      permission?: string
    }>
  }>
}

export const clientConfig = rawConfig as ClientConfig
export const portalConfig = rawPortal as PortalConfig

const ROUTE_FEATURES: Record<string, keyof ClientConfig["features"]> = {
  "/users": "userManagement",
  "/access-control": "accessControl",
  "/keys": "accessControl",
  "/audit-logs": "auditLog",
  "/observability": "observability",
  "/files": "fileUpload",
  "/api/pipes/ui/": "pipes",
  "/api/bots/ui/": "bots",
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
