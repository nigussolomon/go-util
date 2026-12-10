import { useEffect, useState } from "react"

import {
  useActivateUserMutation,
  useDeactivateUserMutation,
  useGetUsersQuery,
  type AdminUser,
} from "@workspace/api"
import { HugeiconsIcon } from "@hugeicons/react"
import { Cancel01Icon, Edit01Icon, PlusSignIcon, Shield01Icon, Tick01Icon, UserAdd01Icon, UserRemove01Icon } from "@hugeicons/core-free-icons"
import { Button } from "@workspace/ui/components/button"
import { StatusBadge } from "@workspace/ui/components/status-badge"
import { displayPhone } from "@workspace/ui/lib/phone"
import { UserFormDialog } from "@/components/user-form-dialog"
import { UserRolesDialog } from "@/components/user-roles-dialog"
import {
  DataTable,
  type DataTableColumn,
} from "@workspace/ui/components/data-table"

export function UsersPage() {
  const [input, setInput] = useState("")
  const [search, setSearch] = useState("")
  const [page, setPage] = useState(1)
  const [limit, setLimit] = useState(10)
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

  const rows = data?.data?.data ?? []
  const meta = data?.data?.meta ?? {}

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
              label: "Active",
              tone: "success",
              icon: <HugeiconsIcon icon={Tick01Icon} strokeWidth={2} />,
            },
            inactive: {
              label: "Inactive",
              tone: "neutral",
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
            onClick={() =>
              row.isActive
                ? void deactivate(row.id)
                : void activate(row.id)
            }
          >
            <HugeiconsIcon
              icon={row.isActive ? UserRemove01Icon : UserAdd01Icon}
              strokeWidth={2}
              className="size-4"
            />
          </Button>
        </div>
      ),
    },
  ]

  return (
    <div className="w-full space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-lg font-semibold">User Management</h2>
          <p className="text-sm text-muted-foreground">
            Manage accounts and their access in one place.
          </p>
        </div>
        <Button onClick={() => setForm({ open: true })}>
          <HugeiconsIcon icon={PlusSignIcon} strokeWidth={2} className="size-4" />
          Add user
        </Button>
      </div>
      <DataTable
        data={rows}
        config={{
          columns,
          getRowId: (row) => row.id,
          search: input,
          onSearchChange: setInput,
          searchPlaceholder: "Search users…",
          manual: true,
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
          emptyMessage: isLoading ? "Loading…" : "No users found.",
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
    </div>
  )
}
