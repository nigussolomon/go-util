"use client"

import { createContext, useContext, useMemo, useState, type ReactNode } from "react"

import { portalConfig } from "@/config/client-config"
import type { SidebarTeam } from "@/config/sidebar-types"

type WorkspaceContextValue = {
  workspace: SidebarTeam
  workspaceId: string
  setWorkspace: (workspace: SidebarTeam) => void
}

const WorkspaceContext = createContext<WorkspaceContextValue | null>(null)

export function WorkspaceProvider({ children }: { children: ReactNode }) {
  const teams: SidebarTeam[] = portalConfig.workspaces.map((workspace) => ({
    id: workspace.id,
    name: workspace.name,
    description: workspace.description,
    logo: null,
  }))
  const [workspace, setWorkspace] = useState<SidebarTeam>(teams[0] ?? { name: "Workspace", logo: null })
  const value = useMemo(
    () => ({ workspace, workspaceId: workspace.id ?? "", setWorkspace }),
    [workspace],
  )
  return <WorkspaceContext.Provider value={value}>{children}</WorkspaceContext.Provider>
}

export function useWorkspace() {
  const value = useContext(WorkspaceContext)
  if (!value) throw new Error("useWorkspace must be used inside WorkspaceProvider")
  return value
}
