"use client"

import type { ComponentProps } from "react"

import {
  useGetAuditLogsQuery,
  useGetFilesQuery,
  useGetRolesQuery,
  useGetUsersQuery,
  type AuditLog,
} from "@workspace/api"
import { HugeiconsIcon } from "@hugeicons/react"
import {
  File01Icon,
  HistoryIcon,
  Shield01Icon,
  UserIcon,
} from "@hugeicons/core-free-icons"
import { useAuth } from "@workspace/auth"
import { Button } from "@workspace/ui/components/button"
import { Skeleton } from "@workspace/ui/components/skeleton"
import { StatusBadge } from "@workspace/ui/components/status-badge"
import { formatDateTime, formatNumber, formatRelativeTime } from "@workspace/ui/lib/format"

import { useAppRoute } from "@/router"

type StatCardProps = {
  label: string
  value: number | undefined
  icon: ComponentProps<typeof HugeiconsIcon>["icon"]
  loading?: boolean
  onClick?: () => void
}

function StatCard({ label, value, icon, loading, onClick }: StatCardProps) {
  return (
    <button
      type="button"
      onClick={onClick}
      disabled={!onClick}
      className="rounded-lg border border-border p-4 text-left transition-colors hover:bg-muted disabled:pointer-events-none"
    >
      <div className="flex items-center justify-between gap-2">
        <span className="text-sm text-muted-foreground">{label}</span>
        <HugeiconsIcon icon={icon} strokeWidth={2} className="size-4 text-muted-foreground" />
      </div>
      <div className="mt-2 text-2xl font-semibold">
        {loading ? <Skeleton className="h-8 w-16" /> : formatNumber(value ?? 0)}
      </div>
    </button>
  )
}

function statusTone(status?: number) {
  if (status === undefined) return "neutral"
  if (status >= 500) return "danger"
  if (status >= 400) return "warning"
  if (status >= 200 && status < 300) return "success"
  return "neutral"
}

export function DashboardPage() {
  const { navigate } = useAppRoute()
  const { hasPermission } = useAuth()
  const canUsers = hasPermission("users.manage")
  const canRoles = hasPermission("admin.access")
  const canFiles = hasPermission("files.read")
  const canAudit = hasPermission("admin.access")

  const { data: users, isLoading: usersLoading } = useGetUsersQuery(
    { page: 1, limit: 1 },
    { skip: !canUsers },
  )
  const { data: roles, isLoading: rolesLoading } = useGetRolesQuery(undefined, {
    skip: !canRoles,
  })
  const { data: files, isLoading: filesLoading } = useGetFilesQuery(
    { page: 1, limit: 1 },
    { skip: !canFiles },
  )
  const { data: audit, isLoading: auditLoading } = useGetAuditLogsQuery(
    { page: 1, limit: 5 },
    { skip: !canAudit },
  )

  const recent: AuditLog[] = audit?.data ?? []

  return (
    <div className="w-full space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-lg font-semibold">Dashboard</h2>
          <p className="text-sm text-muted-foreground">
            A quick overview of your workspace.
          </p>
        </div>
        <div className="flex gap-2">
          {canUsers ? (
            <Button variant="outline" onClick={() => navigate("/users")}>
              Manage users
            </Button>
          ) : null}
          {canAudit ? (
            <Button onClick={() => navigate("/audit-logs")}>View audit log</Button>
          ) : null}
        </div>
      </div>

      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {canUsers ? (
          <StatCard
            label="Users"
            value={Number(users?.data?.meta?.total ?? 0)}
            icon={UserIcon}
            loading={usersLoading}
            onClick={() => navigate("/users")}
          />
        ) : null}
        {canRoles ? (
          <StatCard
            label="Roles"
            value={roles?.data?.length}
            icon={Shield01Icon}
            loading={rolesLoading}
            onClick={() => navigate("/access-control")}
          />
        ) : null}
        {canFiles ? (
          <StatCard
            label="Files"
            value={Number(files?.meta?.total ?? 0)}
            icon={File01Icon}
            loading={filesLoading}
            onClick={() => navigate("/files")}
          />
        ) : null}
        {canAudit ? (
          <StatCard
            label="Audit events"
            value={Number(audit?.meta?.total ?? 0)}
            icon={HistoryIcon}
            loading={auditLoading}
            onClick={() => navigate("/audit-logs")}
          />
        ) : null}
      </div>

      {canAudit ? (
        <section className="space-y-3">
          <div className="flex items-center justify-between">
            <h3 className="font-medium">Recent activity</h3>
            <Button variant="ghost" size="sm" onClick={() => navigate("/audit-logs")}>
              View all
            </Button>
          </div>
          <div className="divide-y rounded-lg border border-border">
            {auditLoading ? (
              <div className="space-y-2 p-4">
                <Skeleton className="h-5 w-full" />
                <Skeleton className="h-5 w-full" />
                <Skeleton className="h-5 w-full" />
              </div>
            ) : recent.length === 0 ? (
              <p className="p-4 text-sm text-muted-foreground">No activity yet.</p>
            ) : (
              recent.map((event) => (
                <button
                  key={event.id}
                  type="button"
                  onClick={() => navigate("/audit-logs")}
                  className="flex w-full flex-wrap items-center justify-between gap-2 p-3 text-left hover:bg-muted"
                >
                  <div className="flex min-w-0 items-center gap-3">
                    <StatusBadge
                      label={event.action}
                      tone={statusTone(event.status)}
                    />
                    <span className="truncate text-sm text-muted-foreground">
                      {event.entity}
                    </span>
                  </div>
                  <span className="text-xs text-muted-foreground" title={formatDateTime(event.createdAt)}>
                    {formatRelativeTime(event.createdAt)}
                  </span>
                </button>
              ))
            )}
          </div>
        </section>
      ) : null}
    </div>
  )
}
