import { useEffect, useState } from "react"

import {
  useActivateUserMutation,
  useDeactivateUserMutation,
  useGetUsersQuery,
  type AdminUser,
} from "@workspace/api"
import { HugeiconsIcon } from "@hugeicons/react"
import { UserAdd01Icon, UserRemove01Icon } from "@hugeicons/core-free-icons"
import { Button } from "@workspace/ui/components/button"
import {
  DataTable,
  type DataTableColumn,
} from "@workspace/ui/components/data-table"

export function UsersPage() {
  const [input, setInput] = useState("")
  const [search, setSearch] = useState("")
  const [page, setPage] = useState(1)
  const [limit, setLimit] = useState(10)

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
    },
    {
      key: "isActive",
      header: "Status",
      value: (row) => (row.isActive ? "active" : "inactive"),
      render: (row) => (
        <span
          className={`rounded-full px-2 py-0.5 text-xs font-medium ${
            row.isActive
              ? "bg-emerald-500/10 text-emerald-700 dark:text-emerald-400"
              : "bg-muted text-muted-foreground"
          }`}
        >
          {row.isActive ? "Active" : "Inactive"}
        </span>
      ),
    },
    {
      key: "actions",
      header: "",
      render: (row) => (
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
    </div>
  )
}
