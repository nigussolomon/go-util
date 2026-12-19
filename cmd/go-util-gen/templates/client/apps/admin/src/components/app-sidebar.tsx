"use client"

import * as React from "react"

import { useGetHealthQuery } from "@workspace/api"
import {
  NavUser,
  useRouteAccess,
  useWorkspace,
  WorkspaceSwitcher,
} from "@workspace/auth"

import { NavMain } from "@/components/nav-main"
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
  SidebarRail,
} from "@workspace/ui/components/sidebar"
import { Separator } from "@workspace/ui/components/separator"
import type { SidebarConfig } from "@/config/sidebar-types"
import { clientConfig } from "@/config/client-config"
import { sidebarConfig as defaultConfig } from "@/config/sidebar"

export function AppSidebar({
  config = defaultConfig,
  onSignOut,
  onNavigate,
  ...props
}: React.ComponentProps<typeof Sidebar> & {
  config?: SidebarConfig
  onSignOut?: () => void
  onNavigate?: (url: string) => void
}) {
  const { workspaceId } = useWorkspace()
  const { canRoute } = useRouteAccess()
  const { data: health } = useGetHealthQuery(undefined, {
    skip: clientConfig.features.pipes === false && clientConfig.features.bots === false,
  })
  const pipesDisabledAtRuntime = health?.features?.pipes === false
  const botsDisabledAtRuntime = health?.features?.bots === false
  const sections = config.sections
    .map((section) => ({
      ...section,
      items: section.items.filter((item) => {
        if (item.url === "/api/pipes/ui/" && pipesDisabledAtRuntime) return false
        if (item.url === "/api/bots/ui/" && botsDisabledAtRuntime) return false
        const scope = (item as { workspaces?: string[] }).workspaces
        if (!canRoute(item.url)) return false
        return !scope || scope.length === 0 || scope.includes(workspaceId)
      }),
    }))
    .filter((section) => section.items.length > 0)

  return (
    <Sidebar collapsible="icon" {...props}>
      <SidebarHeader className="gap-0">
        {config.teams.length > 0 ? (
          <WorkspaceSwitcher />
        ) : null}
        <Separator />
      </SidebarHeader>
      <SidebarContent>
        {sections.map((section) => (
          <NavMain
            key={section.label}
            label={section.label}
            items={section.items}
            onNavigate={onNavigate}
          />
        ))}
      </SidebarContent>
      <SidebarFooter className="gap-2">
        {config.user ? (
          <>
            <Separator />
            <NavUser user={config.user} onLogout={onSignOut} onNavigate={onNavigate} />
          </>
        ) : null}
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>
  )
}
