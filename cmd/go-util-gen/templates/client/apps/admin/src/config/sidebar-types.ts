import type { ReactNode } from "react"

export type SidebarSubItem = {
  title: string
  url: string
  external?: boolean
}

// Icons are required so every entry stays identifiable when the sidebar is
// collapsed to icon-only mode.
export type SidebarNavItem = {
  title: string
  url: string
  icon: ReactNode
  external?: boolean
  isActive?: boolean
  items?: SidebarSubItem[]
}

export type SidebarSection = {
  label: string
  items: SidebarNavItem[]
}

import type { SidebarTeam, SidebarUser } from "@workspace/auth"

export type { SidebarTeam, SidebarUser }

export type SidebarConfig = {
  teams: SidebarTeam[]
  sections: SidebarSection[]
  user: SidebarUser | null
}
