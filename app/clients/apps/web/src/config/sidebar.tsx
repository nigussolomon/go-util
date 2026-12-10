import { HugeiconsIcon } from "@hugeicons/react"
import {
  LayoutBottomIcon,
  HomeIcon,
  UserIcon,
  Shield01Icon,
  HistoryIcon,
} from "@hugeicons/core-free-icons"

import type { SidebarConfig } from "./sidebar-types"

export const sidebarConfig: SidebarConfig = {
  teams: [
    {
      name: "Workspace",
      logo: <HugeiconsIcon icon={LayoutBottomIcon} strokeWidth={2} />,
    },
  ],
  sections: [
    {
      label: "Overview",
      items: [
        {
          title: "Dashboard",
          url: "/dashboard",
          icon: <HugeiconsIcon icon={HomeIcon} strokeWidth={2} />,
          isActive: true,
        },
      ],
    },
    {
      label: "Administrative",
      items: [
        {
          title: "Users",
          url: "/users",
          icon: <HugeiconsIcon icon={UserIcon} strokeWidth={2} />,
        },
        {
          title: "Access Control",
          url: "/access-control",
          icon: <HugeiconsIcon icon={Shield01Icon} strokeWidth={2} />,
        },
        {
          title: "Audit Log",
          url: "/audit-logs",
          icon: <HugeiconsIcon icon={HistoryIcon} strokeWidth={2} />,
        },
      ],
    },
  ],
  user: null,
}
