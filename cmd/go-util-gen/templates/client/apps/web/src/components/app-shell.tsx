"use client"

import type { ReactNode } from "react"

import {
  NavUser,
  useAuth,
  useRouteAccess,
  WorkspaceSwitcher,
} from "@workspace/auth"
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
  SidebarHeader,
  SidebarInset,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarProvider,
  SidebarTrigger,
} from "@workspace/ui/components/sidebar"
import { ImpersonationBanner } from "@workspace/auth"
import { formatInitials } from "@workspace/ui/lib/format"
import { clientConfig } from "@/config/client-config"

import { portalConfig } from "@/config/client-config"
import { useAppRoute } from "@/router"

export function AppShell({ title, children }: { title: string; children?: ReactNode }) {
  const { user } = useAuth()
  const { route, navigate } = useAppRoute()
  const { logout } = useAuth()
  const { canRoute } = useRouteAccess()

  return (
    <SidebarProvider>
      <Sidebar collapsible="icon">
        <SidebarHeader className="gap-0">
          <WorkspaceSwitcher />
          <Separator />
        </SidebarHeader>
        <SidebarContent>
          <SidebarGroup>
            <SidebarGroupLabel>Account</SidebarGroupLabel>
            <SidebarGroupContent>
              <SidebarMenu>
                {portalConfig.navigation.flatMap((section) =>
                  section.items.filter((item) => canRoute(item.url)).map((item) => (
                    <SidebarMenuItem key={item.url}>
                      <SidebarMenuButton
                        isActive={route === item.url}
                        onClick={() => navigate(item.url as never)}
                      >
                        {item.icon === "Settings01Icon" ? (
                          <HugeiconsIcon icon={Settings01Icon} strokeWidth={2} />
                        ) : null}
                        <span className="group-data-[collapsible=icon]:hidden">{item.title}</span>
                      </SidebarMenuButton>
                    </SidebarMenuItem>
                  )),
                )}
              </SidebarMenu>
            </SidebarGroupContent>
          </SidebarGroup>
        </SidebarContent>
        <SidebarFooter className="gap-2">
          {user ? (
            <>
              <Separator />
              <NavUser
                user={{
                  name: user.name?.trim() ? user.name : (user.email ?? "User"),
                  email: user.email ?? "",
                  fallback: formatInitials(
                    user.name?.trim() ? user.name : (user.email ?? ""),
                    "U",
                  ),
                }}
                onLogout={() => void logout().then(() => navigate("/"))}
                onNavigate={(url) => navigate(url as never)}
                showThemeToggle={clientConfig.userMenu.showThemeToggle}
                showLogout={clientConfig.userMenu.showLogout}
                themeShortcut={clientConfig.theme.themeToggleShortcut}
              />
            </>
          ) : null}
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
