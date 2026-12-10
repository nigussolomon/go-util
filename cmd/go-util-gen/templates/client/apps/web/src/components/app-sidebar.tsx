"use client"

import * as React from "react"

import { NavMain } from "@/components/nav-main"
import { NavUser } from "@/components/nav-user"
import { TeamSwitcher } from "@/components/team-switcher"
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
  SidebarRail,
} from "@workspace/ui/components/sidebar"
import type { SidebarConfig } from "@/config/sidebar-types"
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
  return (
    <Sidebar collapsible="icon" {...props}>
      <SidebarHeader>
        {config.teams.length > 0 ? (
          <TeamSwitcher teams={config.teams} />
        ) : null}
      </SidebarHeader>
      <SidebarContent>
        {config.sections.map((section) => (
          <NavMain
            key={section.label}
            label={section.label}
            items={section.items}
            onNavigate={onNavigate}
          />
        ))}
      </SidebarContent>
      <SidebarFooter>
        {config.user ? <NavUser user={config.user} onLogout={onSignOut} /> : null}
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>
  )
}
