import * as React from "react"

import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@workspace/ui/components/collapsible"
import { Popover, PopoverContent, PopoverTrigger } from "@workspace/ui/components/popover"
import {
  SidebarGroup,
  SidebarGroupLabel,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarMenuSub,
  SidebarMenuSubButton,
  SidebarMenuSubItem,
  useSidebar,
} from "@workspace/ui/components/sidebar"
import { HugeiconsIcon } from "@hugeicons/react"
import { ArrowRight01Icon, ArrowUpRight01Icon } from "@hugeicons/core-free-icons"
import type { SidebarNavItem } from "@/config/sidebar-types"

function linkHandler(
  onNavigate: ((url: string) => void) | undefined,
  url: string,
) {
  return (event: React.MouseEvent<HTMLAnchorElement>) => {
    if (!onNavigate) return
    event.preventDefault()
    onNavigate(url)
  }
}

function CollapsedGroupFlyout({
  item,
  onNavigate,
}: {
  item: SidebarNavItem
  onNavigate?: (url: string) => void
}) {
  const [open, setOpen] = React.useState(false)
  const closeTimer = React.useRef<ReturnType<typeof setTimeout> | null>(null)

  React.useEffect(
    () => () => {
      if (closeTimer.current) clearTimeout(closeTimer.current)
    },
    [],
  )

  const show = () => {
    if (closeTimer.current) clearTimeout(closeTimer.current)
    setOpen(true)
  }
  const hide = () => {
    closeTimer.current = setTimeout(() => setOpen(false), 150)
  }

  return (
    <SidebarMenuItem>
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          <SidebarMenuButton
            isActive={item.isActive}
            onMouseEnter={show}
            onMouseLeave={hide}
          >
            {item.icon}
            <span className="group-data-[collapsible=icon]:hidden">
              {item.title}
            </span>
            <HugeiconsIcon
              icon={ArrowRight01Icon}
              strokeWidth={2}
              className="!size-4 ml-auto transition-transform duration-200 group-data-[collapsible=icon]:hidden group-data-[state=open]/collapsible:rotate-90"
            />
          </SidebarMenuButton>
        </PopoverTrigger>
        <PopoverContent
          side="right"
          align="center"
          sideOffset={6}
          className="w-56 gap-0 p-2"
          onMouseEnter={show}
          onMouseLeave={hide}
        >
          <div className="px-2 pt-0.5 text-xs font-medium leading-none text-muted-foreground">
            {item.title}
          </div>
          <div className="mt-[9px] flex flex-col gap-0.5">
            {item.items?.map((subItem) => (
              <a
                key={subItem.title}
                href={subItem.url}
                onClick={linkHandler(onNavigate, subItem.url)}
                className="rounded-lg px-2 py-1 text-sm text-sidebar-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground"
              >
                {subItem.title}
              </a>
            ))}
          </div>
        </PopoverContent>
      </Popover>
    </SidebarMenuItem>
  )
}

export function NavMain({
  items,
  label = "Platform",
  onNavigate,
}: {
  items: SidebarNavItem[]
  label?: string
  onNavigate?: (url: string) => void
}) {
  const { state, isMobile } = useSidebar()
  const collapsed = state === "collapsed" && !isMobile

  if (items.length === 0) return null

  return (
    <SidebarGroup>
      <SidebarGroupLabel>{label}</SidebarGroupLabel>
      <SidebarMenu>
        {items.map((item) => {
          if (!item.items?.length) {
            return (
              <SidebarMenuItem key={item.title}>
                <SidebarMenuButton
                  asChild
                  tooltip={item.title}
                  isActive={item.isActive}
                >
                  <a
                    href={item.url}
                    target={item.external ? "_blank" : undefined}
                    rel={item.external ? "noopener noreferrer" : undefined}
                    onClick={
                      item.external ? undefined : linkHandler(onNavigate, item.url)
                    }
                  >
                    {item.icon}
                    <span className="group-data-[collapsible=icon]:hidden">
                      {item.title}
                    </span>
                    {item.external ? (
                      <HugeiconsIcon
                        icon={ArrowUpRight01Icon}
                        strokeWidth={2}
                        className="!size-3.5 ml-auto text-muted-foreground group-data-[collapsible=icon]:hidden"
                      />
                    ) : null}
                  </a>
                </SidebarMenuButton>
              </SidebarMenuItem>
            )
          }

          if (collapsed) {
            return (
              <CollapsedGroupFlyout
                key={item.title}
                item={item}
                onNavigate={onNavigate}
              />
            )
          }

          return (
            <Collapsible
              key={item.title}
              asChild
              defaultOpen={item.isActive}
              className="group/collapsible"
            >
              <SidebarMenuItem>
                <CollapsibleTrigger asChild>
                  <SidebarMenuButton tooltip={item.title} isActive={item.isActive}>
                    {item.icon}
                    <span className="group-data-[collapsible=icon]:hidden">
                      {item.title}
                    </span>
                    <HugeiconsIcon
                      icon={ArrowRight01Icon}
                      strokeWidth={2}
                      className="!size-4 ml-auto transition-transform duration-200 group-data-[collapsible=icon]:hidden group-data-[state=open]/collapsible:rotate-90"
                    />
                  </SidebarMenuButton>
                </CollapsibleTrigger>
                <CollapsibleContent>
                  <SidebarMenuSub>
                    {item.items.map((subItem) => (
                      <SidebarMenuSubItem key={subItem.title}>
                        <SidebarMenuSubButton asChild>
                          <a
                            href={subItem.url}
                            onClick={linkHandler(onNavigate, subItem.url)}
                          >
                            <span>{subItem.title}</span>
                          </a>
                        </SidebarMenuSubButton>
                      </SidebarMenuSubItem>
                    ))}
                  </SidebarMenuSub>
                </CollapsibleContent>
              </SidebarMenuItem>
            </Collapsible>
          )
        })}
      </SidebarMenu>
    </SidebarGroup>
  )
}
