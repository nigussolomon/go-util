import type { ReactNode } from "react"

import { ImpersonationBanner, useAuth } from "@workspace/auth"
import {
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbList,
  BreadcrumbPage,
} from "@workspace/ui/components/breadcrumb"
import { formatInitials } from "@workspace/ui/lib/format"
import { Separator } from "@workspace/ui/components/separator"
import {
  SidebarInset,
  SidebarProvider,
  SidebarTrigger,
} from "@workspace/ui/components/sidebar"

import { AppSidebar } from "@/components/app-sidebar"
import { sidebarConfig } from "@/config/sidebar"
import { useAppRoute, type AppRoute } from "@/router"

export function AppShell({
  title,
  children,
}: {
  title: string
  children?: ReactNode
}) {
  const { user } = useAuth()
  const { route, navigate } = useAppRoute()

  const config = {
    ...sidebarConfig,
    sections: sidebarConfig.sections.map((section) => ({
      ...section,
      items: section.items.map((item) => ({
        ...item,
        isActive: item.url === route,
      })),
    })),
    user: user
      ? {
          name: user.name?.trim() ? user.name : (user.email ?? "User"),
          email: user.email ?? "",
          fallback: formatInitials(
            user.name?.trim() ? user.name : (user.email ?? ""),
            "U",
          ),
        }
      : null,
  }

  return (
    <SidebarProvider>
      <AppSidebar
        config={config}
        onSignOut={() => navigate("/signout")}
        onNavigate={(url) => navigate(url as AppRoute)}
      />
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
