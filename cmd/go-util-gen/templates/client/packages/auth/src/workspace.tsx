"use client"

import {
  createContext,
  useContext,
  useMemo,
  useState,
  type ReactNode,
} from "react"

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

type WorkspaceContextValue = {
  teams: SidebarTeam[]
  workspace: SidebarTeam
  workspaceId: string
  setWorkspace: (workspace: SidebarTeam) => void
}

const WorkspaceContext = createContext<WorkspaceContextValue | null>(null)

export function WorkspaceProvider({
  teams,
  children,
}: {
  teams: SidebarTeam[]
  children: ReactNode
}) {
  const [workspace, setWorkspace] = useState<SidebarTeam>(
    teams[0] ?? { name: "Workspace", logo: null },
  )
  const value = useMemo(
    () => ({
      teams,
      workspace,
      workspaceId: workspace.id ?? "",
      setWorkspace,
    }),
    [teams, workspace],
  )
  return (
    <WorkspaceContext.Provider value={value}>{children}</WorkspaceContext.Provider>
  )
}

export function useWorkspace() {
  const value = useContext(WorkspaceContext)
  if (!value) throw new Error("useWorkspace must be used inside WorkspaceProvider")
  return value
}
