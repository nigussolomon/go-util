import { HugeiconsIcon } from "@hugeicons/react"
import {
  LayoutBottomIcon,
  BoxIcon,
  GlobeIcon,
  HomeIcon,
  UserIcon,
  Shield01Icon,
  HistoryIcon,
  File01Icon,
  Key01Icon,
  Settings01Icon,
  Time04Icon,
  DatabaseSyncIcon,
  BotIcon,
} from "@hugeicons/core-free-icons"

import { isRouteEnabled, portalConfig } from "./client-config"
import type { SidebarConfig } from "./sidebar-types"

// Icon names in client.config.json resolve through this map. Add an icon here
// when a config entry needs one — do not import icons directly into pages.
const ICONS: Record<string, typeof LayoutBottomIcon> = {
  LayoutBottomIcon,
  BoxIcon,
  GlobeIcon,
  HomeIcon,
  UserIcon,
  Shield01Icon,
  HistoryIcon,
  File01Icon,
  Key01Icon,
  Settings01Icon,
  Time04Icon,
  DatabaseSyncIcon,
  BotIcon,
}

function icon(name: string) {
  return <HugeiconsIcon icon={ICONS[name] ?? LayoutBottomIcon} strokeWidth={2} />
}

export const sidebarConfig: SidebarConfig = {
  teams: portalConfig.workspaces.map((workspace) => ({
    id: workspace.id,
    name: workspace.name,
    description: workspace.description,
    logo: workspace.logoUrl ? (
      <img src={workspace.logoUrl} alt="" className="size-4 rounded" />
    ) : (
      icon(workspace.logo)
    ),
  })),
  sections: portalConfig.navigation
    .map((section) => ({
      label: section.label,
      items: section.items
        .filter((item) => isRouteEnabled(item.url))
        .map((item) => ({
          title: item.title,
          url: item.url,
          icon: icon(item.icon),
          ...(item.external ? { external: true } : {}),
          ...(item.workspaces ? { workspaces: item.workspaces } : {}),
        })),
    }))
    .filter((section) => section.items.length > 0),
  user: null,
}
