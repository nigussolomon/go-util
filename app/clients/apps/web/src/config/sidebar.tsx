import { HugeiconsIcon } from "@hugeicons/react"
import { LayoutBottomIcon, BoxIcon, Settings01Icon } from "@hugeicons/core-free-icons"

import type { SidebarTeam } from "@workspace/auth"
import { portalConfig } from "./client-config"

const ICONS: Record<string, typeof LayoutBottomIcon> = {
  LayoutBottomIcon,
  BoxIcon,
  Settings01Icon,
}

export const webTeams: SidebarTeam[] = portalConfig.workspaces.map((workspace) => ({
  id: workspace.id,
  name: workspace.name,
  description: workspace.description,
  logo: workspace.logoUrl ? (
    <img src={workspace.logoUrl} alt="" className="size-4 rounded" />
  ) : (
    <HugeiconsIcon icon={ICONS[workspace.logo] ?? LayoutBottomIcon} strokeWidth={2} />
  ),
}))
