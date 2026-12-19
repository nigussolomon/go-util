import { useEffect, useState } from "react"

import {
  useActivateUserMutation,
  useDeactivateUserMutation,
  useDeleteUserMutation,
  useGetUsersQuery,
  type AdminUser,
} from "@workspace/api"
import { Can, useAuth } from "@workspace/auth"
import { HugeiconsIcon } from "@hugeicons/react"
import {
  Cancel01Icon,
  Download01Icon,
  Edit01Icon,
  EyeIcon,
  PlusSignIcon,
  Shield01Icon,
  Tick01Icon,
  TrashIcon,
  UserAdd01Icon,
  UserRemove01Icon,
  UserIcon,
} from "@hugeicons/core-free-icons"
import { Button } from "@workspace/ui/components/button"
import { ContainedSelect } from "@workspace/ui/components/contained-select"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@workspace/ui/components/dialog"
import { StatusBadge, type StatusTone } from "@workspace/ui/components/status-badge"
import { useToast } from "@workspace/ui/components/toaster"
import { displayPhone } from "@workspace/ui/lib/format"
import { clientConfig } from "@/config/client-config"
import { UserFormDialog } from "@/components/user-form-dialog"
import { UserRolesDialog } from "@/components/user-roles-dialog"
import {
  DataTable,
  type DataTableColumn,
} from "@workspace/ui/components/data-table"

export function UsersPage() {
  const toast = useToast()
  const { startImpersonation } = useAuth()
  const [impersonating, setImpersonating] = useState<AdminUser | null>(null)
  const impersonationPortals = clientConfig.portals.filter((item) =>
    item.roleTypes.includes("user"),
  )
  const [portal, setPortal] = useState(impersonationPortals[0]?.id ?? "web")
  const [impersonatingBusy, setImpersonatingBusy] = useState(false)
  const [input, setInput] = useState("")
  const [search, setSearch] = useState("")
  const [page, setPage] = useState(1)
  const [limit, setLimit] = useState(clientConfig.table.defaultPageSize)
  const [selected, setSelected] = useState<AdminUser[]>([])
  const [viewing, setViewing] = useState<AdminUser | null>(null)
  const [form, setForm] = useState<{ open: boolean; user?: AdminUser }>({
    open: false,
  })
  const [rolesForm, setRolesForm] = useState<{ open: boolean; user?: AdminUser }>({
    open: false,
  })

  useEffect(() => {
    const timer = setTimeout(() => {
      setSearch(input)
      setPage(1)
    }, 300)
    return () => clearTimeout(timer)
  }, [input])

  const { data, isLoading, isFetching } = useGetUsersQuery({
    page,
    limit,
    q: search || undefined,
  })
  const [activate] = useActivateUserMutation()
  const [deactivate] = useDeactivateUserMutation()
  const [deleteUser] = useDeleteUserMutation()

  const rows = data?.data?.data ?? []
  const meta = data?.data?.meta ?? {}

  async function bulk(operation: "activate" | "deactivate" | "delete") {
    try {
      for (const user of selected) {
        if (operation === "activate") await activate(user.id).unwrap()
        else if (operation === "deactivate") await deactivate(user.id).unwrap()
        else await deleteUser(user.id).unwrap()
      }
      toast.success(`${selected.length} user${selected.length === 1 ? "" : "s"} updated`)
      setSelected([])
    } catch {
      toast.error("Could not update every selected user")
    }
  }

  function exportCsv() {
    const headers = ["ID", "Name", "Email", "Phone", "Status"]
    const lines = rows.map((user) =>
      [user.id, user.name ?? "", user.email ?? "", user.phone ?? "", user.isActive ? "active" : "inactive"]
        .map((value) => `"${String(value).replace(/"/g, '""')}"`)
        .join(","),
    )
    const blob = new Blob([[headers.join(","), ...lines].join("\n")], {
      type: "text/csv;charset=utf-8",
    })
    const url = URL.createObjectURL(blob)
    const link = document.createElement("a")
    link.href = url
    link.download = "users.csv"
    link.click()
    URL.revokeObjectURL(url)
    toast.success("Users exported")
  }

  const columns: DataTableColumn<AdminUser>[] = [
    {
      key: "id",
      header: "ID",
      value: (row) => row.id,
    },
    {
      key: "name",
      header: "Name",
      value: (row) => row.name ?? "",
      render: (row) =>
        row.name ? <span className="font-medium">{row.name}</span> : null,
    },
    { key: "email", header: "Email" },
    {
      key: "phone",
      header: "Phone",
      value: (row) => row.phone ?? "",
      render: (row) => (row.phone ? displayPhone(row.phone) : null),
    },
    {
      key: "isActive",
      header: "Status",
      value: (row) => (row.isActive ? "active" : "inactive"),
      render: (row) => (
        <StatusBadge
          value={row.isActive ? "active" : "inactive"}
          variants={{
            active: {
              label: clientConfig.statusBadges.active?.label ?? "Active",
              tone: (clientConfig.statusBadges.active?.tone ?? "success") as StatusTone,
              icon: <HugeiconsIcon icon={Tick01Icon} strokeWidth={2} />,
            },
            inactive: {
              label: clientConfig.statusBadges.inactive?.label ?? "Inactive",
              tone: (clientConfig.statusBadges.inactive?.tone ?? "neutral") as StatusTone,
              icon: <HugeiconsIcon icon={Cancel01Icon} strokeWidth={2} />,
            },
          }}
        />
      ),
    },
    {
      key: "actions",
      header: "",
      render: (row) => (
        <div className="flex items-center justify-end gap-1">
          <Can permission="admin.impersonate">
            <Button
              variant="ghost"
              size="icon"
              title={`Impersonate ${row.name ?? row.email}`}
              aria-label={`Impersonate ${row.name ?? row.email}`}
              onClick={() => setImpersonating(row)}
            >
              <HugeiconsIcon icon={UserIcon} strokeWidth={2} className="size-4" />
            </Button>
          </Can>
          <Button
            variant="ghost"
            size="icon"
            title={`View ${row.name ?? row.email}`}
            aria-label={`View ${row.name ?? row.email}`}
            onClick={() => setViewing(row)}
          >
            <HugeiconsIcon icon={EyeIcon} strokeWidth={2} className="size-4" />
          </Button>
          <Button
            variant="ghost"
            size="icon"
            title={`Assign roles to ${row.name ?? row.email}`}
            aria-label={`Assign roles to ${row.name ?? row.email}`}
            onClick={() => setRolesForm({ open: true, user: row })}
          >
            <HugeiconsIcon icon={Shield01Icon} strokeWidth={2} className="size-4" />
          </Button>
          <Button
            variant="ghost"
            size="icon"
            title={`Edit ${row.name ?? row.email}`}
            aria-label={`Edit ${row.name ?? row.email}`}
            onClick={() => setForm({ open: true, user: row })}
          >
            <HugeiconsIcon icon={Edit01Icon} strokeWidth={2} className="size-4" />
          </Button>
          <Button
            variant="ghost"
            size="icon"
            title={row.isActive ? "Deactivate user" : "Activate user"}
            aria-label={row.isActive ? "Deactivate user" : "Activate user"}
            disabled={isFetching}
            onClick={() => {
              const action = row.isActive ? deactivate(row.id) : activate(row.id)
              void action
                .unwrap()
                .then(() =>
                  toast.success(row.isActive ? "User deactivated" : "User activated"),
                )
                .catch(() =>
                  toast.error(
                    row.isActive
                      ? "Could not deactivate user"
                      : "Could not activate user",
                  ),
                )
            }}
          >
            <HugeiconsIcon
              icon={row.isActive ? UserRemove01Icon : UserAdd01Icon}
              strokeWidth={2}
              className="size-4"
            />
          </Button>
          <Button
            variant="ghost"
            size="icon"
            title={`Delete ${row.name ?? row.email}`}
            aria-label={`Delete ${row.name ?? row.email}`}
            disabled={isFetching}
            onClick={() =>
              void deleteUser(row.id)
                .unwrap()
                .then(() => toast.success("User deleted"))
                .catch(() => toast.error("Could not delete user"))
            }
          >
            <HugeiconsIcon icon={TrashIcon} strokeWidth={2} className="size-4" />
          </Button>
        </div>
      ),
    },
  ]

  return (
    <div className="w-full space-y-4">
      <div>
        <h2 className="text-lg font-semibold">User Management</h2>
        <p className="text-sm text-muted-foreground">
          Manage accounts and their access in one place.
        </p>
      </div>
      <DataTable
        data={rows}
        config={{
          columns,
          getRowId: (row) => row.id,
          selectable: true,
          onSelectionChange: setSelected,
          search: input,
          onSearchChange: setInput,
          searchPlaceholder: "Search users…",
          manual: true,
          pageSizeOptions: clientConfig.table.pageSizeOptions,
          pagination: {
            page,
            pageSize: limit,
            total: meta.total ?? 0,
            pageCount: meta.totalPages ?? 1,
            onPageChange: setPage,
            onPageSizeChange: (size) => {
              setLimit(size)
              setPage(1)
            },
          },
          emptyMessage: isLoading
            ? clientConfig.table.loadingMessage
            : clientConfig.table.emptyMessage,
          actions: (
            <>
              {selected.length > 0 ? (
                <>
                  <Can permission="users.manage" mutation>
                <Button variant="outline" onClick={() => bulk("activate")}>
                  Activate
                </Button>
              </Can>
                  <Can permission="users.manage" mutation>
                <Button variant="outline" onClick={() => bulk("deactivate")}>
                  Deactivate
                </Button>
              </Can>
                  <Can permission="users.manage" mutation>
                <Button variant="destructive" onClick={() => bulk("delete")}>
                  Delete
                </Button>
              </Can>
                </>
              ) : null}
              <Button variant="outline" onClick={exportCsv}>
                <HugeiconsIcon icon={Download01Icon} strokeWidth={2} className="size-4" />
                Export
              </Button>
              <Can permission="users.manage" mutation>
                <Button onClick={() => setForm({ open: true })}>
                  <HugeiconsIcon icon={PlusSignIcon} strokeWidth={2} className="size-4" />
                  Add user
                </Button>
              </Can>
            </>
          ),
        }}
      />

      <UserFormDialog
        open={form.open}
        user={form.user}
        onOpenChange={(open) => setForm({ open, user: open ? form.user : undefined })}
      />
      <UserRolesDialog
        open={rolesForm.open}
        user={rolesForm.user}
        onOpenChange={(open) =>
          setRolesForm({ open, user: open ? rolesForm.user : undefined })
        }
      />
      <Dialog open={viewing !== null} onOpenChange={(open) => !open && setViewing(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{viewing?.name ?? viewing?.email ?? "User"}</DialogTitle>
            <DialogDescription>Account details</DialogDescription>
          </DialogHeader>
          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
            <dt className="text-muted-foreground">ID</dt>
            <dd className="font-mono">{viewing?.id}</dd>
            <dt className="text-muted-foreground">Email</dt>
            <dd>{viewing?.email ?? "—"}</dd>
            <dt className="text-muted-foreground">Name</dt>
            <dd>{viewing?.name ?? "—"}</dd>
            <dt className="text-muted-foreground">Phone</dt>
            <dd>{viewing?.phone ? displayPhone(viewing.phone) : "—"}</dd>
            <dt className="text-muted-foreground">Status</dt>
            <dd>{viewing?.isActive ? "Active" : "Inactive"}</dd>
          </dl>
        </DialogContent>
      </Dialog>
      <Dialog open={impersonating !== null} onOpenChange={(open) => !open && setImpersonating(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Impersonate user</DialogTitle>
            <DialogDescription>
              You will be transferred to the selected portal in read-only mode.
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-4">
            <p className="text-sm">
              Target: <span className="font-medium">{impersonating?.name ?? impersonating?.email}</span>
            </p>
            <ContainedSelect
              label="Portal"
              value={portal}
              onValueChange={setPortal}
              options={impersonationPortals.map((item) => ({ value: item.id, label: item.name }))}
            />
            <DialogFooter>
              <Button variant="outline" onClick={() => setImpersonating(null)}>
                Cancel
              </Button>
              <Button
                disabled={impersonatingBusy}
                onClick={async () => {
                  if (!impersonating) return
                  setImpersonatingBusy(true)
                  try {
                    const url = await startImpersonation(impersonating.id, portal)
                    window.location.href = url
                  } catch {
                    toast.error("Could not start impersonation")
                    setImpersonatingBusy(false)
                  }
                }}
              >
                {impersonatingBusy ? "Starting…" : "Impersonate"}
              </Button>
            </DialogFooter>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  )
}
