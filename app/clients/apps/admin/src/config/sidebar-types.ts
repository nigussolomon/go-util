import type { ReactNode } from "react"

export type SidebarSubItem = {
  title: string
  url: string
}

// Icons are required so every entry stays identifiable when the sidebar is
// collapsed to icon-only mode.
export type SidebarNavItem = {
  title: string
  url: string
  icon: ReactNode
  isActive?: boolean
  items?: SidebarSubItem[]
}

export type SidebarSection = {
  label: string
  items: SidebarNavItem[]
}

export type SidebarTeam = {
  id?: string
  name: string
  logo: ReactNode
  description?: string
}

export type SidebarUser = {
  name: string
  email: string
  avatar?: string
  fallback?: string
}

export type SidebarConfig = {
  teams: SidebarTeam[]
  sections: SidebarSection[]
  user: SidebarUser | null
}
