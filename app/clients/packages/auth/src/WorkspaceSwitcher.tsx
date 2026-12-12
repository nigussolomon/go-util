"use client"

import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuShortcut,
  DropdownMenuTrigger,
} from "@workspace/ui/components/dropdown-menu"
import {
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  useSidebar,
} from "@workspace/ui/components/sidebar"
import { HugeiconsIcon } from "@hugeicons/react"
import { UnfoldMoreIcon } from "@hugeicons/core-free-icons"

import { useWorkspace } from "./workspace"

/** Shared workspace switcher — driven by the portal's config. */
export function WorkspaceSwitcher() {
  const { isMobile } = useSidebar()
  const { teams, workspace: activeTeam, setWorkspace } = useWorkspace()

  if (!activeTeam) return null

  const trigger = (
    <SidebarMenuButton
      size="lg"
      className="data-[state=open]:bg-sidebar-accent data-[state=open]:text-sidebar-accent-foreground group-data-[collapsible=icon]:h-14! group-data-[collapsible=icon]:w-11!"
    >
      <div className="flex aspect-square size-8 items-center justify-center rounded-lg bg-sidebar-primary text-sidebar-primary-foreground">
        {activeTeam.logo}
      </div>
      <div className="grid flex-1 text-left text-sm leading-tight group-data-[collapsible=icon]:hidden">
        <span className="truncate font-medium">{activeTeam.name}</span>
        {activeTeam.description ? (
          <span className="block truncate whitespace-nowrap text-xs text-muted-foreground">
            {activeTeam.description}
          </span>
        ) : null}
      </div>
      {teams.length > 1 ? (
        <HugeiconsIcon
          icon={UnfoldMoreIcon}
          strokeWidth={2}
          className="!size-4 ml-auto group-data-[collapsible=icon]:hidden"
        />
      ) : null}
    </SidebarMenuButton>
  )

  if (teams.length <= 1) {
    return (
      <SidebarMenu>
        <SidebarMenuItem>{trigger}</SidebarMenuItem>
      </SidebarMenu>
    )
  }

  return (
    <SidebarMenu>
      <SidebarMenuItem>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>{trigger}</DropdownMenuTrigger>
          <DropdownMenuContent
            className="w-fit"
            align="start"
            side={isMobile ? "bottom" : "right"}
            sideOffset={4}
          >
            <DropdownMenuLabel className="text-xs text-muted-foreground">
              Workspaces
            </DropdownMenuLabel>
            {teams.map((team, index) => (
              <DropdownMenuItem
                key={team.id ?? team.name}
                onClick={() => setWorkspace(team)}
                className="gap-2 p-2"
              >
                {team.logo ? (
                  <div className="flex size-6 items-center justify-center rounded-md border">
                    {team.logo}
                  </div>
                ) : null}
                {team.name}
                <DropdownMenuShortcut>⌘{index + 1}</DropdownMenuShortcut>
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      </SidebarMenuItem>
    </SidebarMenu>
  )
}
