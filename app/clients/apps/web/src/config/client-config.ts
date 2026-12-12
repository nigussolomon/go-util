import { configureFormatters } from "@workspace/ui/lib/format"

import rawConfig from "../../../../client.config.json"
import rawPortal from "../../portal.config.json"

export type ClientConfig = {
  app: { name: string; tagline: string; version: string; supportUrl: string; docsUrl: string }
  portals: Array<{
    id: string
    name: string
    url: string
    permission: string
    roleTypes: string[]
  }>
  formatting: { locale: string; currency: string; timeZone: string }
  theme: {
    defaultTheme: "light" | "dark" | "system"
    storageKey: string
    primaryColor: string
    radius: string
    themeToggleShortcut: string
  }
  table: { defaultPageSize: number; pageSizeOptions: number[]; emptyMessage: string; loadingMessage: string }
  phone: { defaultCountry: string; visibleCountryCount: number; restrictCountry: string | null }
  userMenu: { showThemeToggle: boolean; showLogout: boolean; logoutUrl: string }
  statusBadges: Record<string, { label: string; tone: string }>
  features: Record<string, boolean>
}

export type PortalConfig = {
  id: string
  name: string
  url: string
  workspaces: Array<{ id: string; name: string; description: string; plan: string; logo: string; logoUrl: string | null; accentColor: string }>
  navigation: Array<{
    label: string
    items: Array<{ title: string; url: string; icon: string; permission?: string; workspaces?: string[] }>
  }>
}

export const clientConfig = rawConfig as ClientConfig
export const portalConfig = rawPortal as PortalConfig

export function applyClientConfig() {
  if (typeof document === "undefined") return
  const root = document.documentElement
  root.style.setProperty("--primary", clientConfig.theme.primaryColor)
  root.style.setProperty("--sidebar-primary", clientConfig.theme.primaryColor)
  root.style.setProperty("--radius", clientConfig.theme.radius)
  configureFormatters(clientConfig.formatting)
}
