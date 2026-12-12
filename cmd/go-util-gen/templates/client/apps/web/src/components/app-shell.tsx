"use client"

import type { ReactNode } from "react"

import { useAuth } from "@workspace/auth"
import { HugeiconsIcon } from "@hugeicons/react"
import { Settings01Icon } from "@hugeicons/core-free-icons"
import {
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbList,
  BreadcrumbPage,
} from "@workspace/ui/components/breadcrumb"
import { Separator } from "@workspace/ui/components/separator"
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarInset,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarProvider,
  SidebarTrigger,
} from "@workspace/ui/components/sidebar"
import { ImpersonationBanner } from "@workspace/auth"

import { portalConfig } from "@/config/client-config"
import { useAppRoute } from "@/router"

export function AppShell({ title, children }: { title: string; children?: ReactNode }) {
  const { user } = useAuth()
  const { route, navigate } = useAppRoute()

  return (
    <SidebarProvider>
      <Sidebar collapsible="icon">
        <SidebarContent>
          <SidebarGroup>
            <SidebarGroupLabel>{portalConfig.name}</SidebarGroupLabel>
            <SidebarGroupContent>
              <SidebarMenu>
                {portalConfig.navigation.flatMap((section) =>
                  section.items.map((item) => (
                    <SidebarMenuItem key={item.url}>
                      <SidebarMenuButton
                        isActive={route === item.url}
                        onClick={() => navigate(item.url as never)}
                      >
                        {item.icon === "Settings01Icon" ? (
                          <HugeiconsIcon icon={Settings01Icon} strokeWidth={2} />
                        ) : null}
                        <span>{item.title}</span>
                      </SidebarMenuButton>
                    </SidebarMenuItem>
                  )),
                )}
              </SidebarMenu>
            </SidebarGroupContent>
          </SidebarGroup>
        </SidebarContent>
        <SidebarFooter className="gap-2">
          <Separator />
          <div className="flex items-center gap-2 px-2 py-1 text-sm">
            <span className="flex size-8 items-center justify-center rounded-lg bg-muted text-xs font-medium">
              {(user?.name ?? user?.email ?? "U").slice(0, 2).toUpperCase()}
            </span>
            <div className="grid min-w-0 flex-1 text-left leading-tight group-data-[collapsible=icon]:hidden">
              <span className="truncate font-medium">{user?.name ?? "User"}</span>
              <span className="truncate text-xs text-muted-foreground">{user?.email ?? ""}</span>
            </div>
          </div>
        </SidebarFooter>
      </Sidebar>
      <SidebarInset>
        <ImpersonationBanner />
        <header className="flex h-16 shrink-0 items-center gap-2 border-b px-4">
          <SidebarTrigger className="-ml-1" />
          <Separator orientation="vertical" className="mr-2 h-4 !self-center" />
          <Breadcrumb>
            <BreadcrumbList>
              <BreadcrumbItem>
                <BreadcrumbPage>{title}</BreadcrumbPage>
              </BreadcrumbItem>
            </BreadcrumbList>
          </Breadcrumb>
        </header>
        <main className="flex flex-1 flex-col gap-4 p-6 pt-4">{children}</main>
      </SidebarInset>
    </SidebarProvider>
  )
}
