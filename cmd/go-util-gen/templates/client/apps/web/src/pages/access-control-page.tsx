import { useEffect, useMemo, useState } from "react"

import {
  useGetAdminPermissionsQuery,
  useGetRolesQuery,
  type Role,
} from "@workspace/api"
import {
  DataTable,
  type DataTableColumn,
} from "@workspace/ui/components/data-table"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@workspace/ui/components/select"

export function AccessControlPage() {
  const [input, setInput] = useState("")
  const [search, setSearch] = useState("")
  const [permissionInput, setPermissionInput] = useState("")
  const [permissionSearch, setPermissionSearch] = useState("")

  useEffect(() => {
    const timer = setTimeout(() => setSearch(input), 300)
    return () => clearTimeout(timer)
  }, [input])

  useEffect(() => {
    const timer = setTimeout(() => setPermissionSearch(permissionInput), 300)
    return () => clearTimeout(timer)
  }, [permissionInput])

  const { data: rolesData, isLoading: rolesLoading } = useGetRolesQuery({
    q: search || undefined,
  })
  const { data: catalogData } = useGetAdminPermissionsQuery()
  const { data: permissionsData, isLoading: permissionsLoading } =
    useGetAdminPermissionsQuery({ q: permissionSearch || undefined })

  const roles = rolesData?.data ?? []
  const catalog = catalogData?.data ?? []
  const filteredPermissions = permissionsData?.data ?? []

  const grouped = useMemo(() => {
    const map = new Map<string, string[]>()
    for (const permission of catalog) {
      const resource = permission.split(".")[0] || "other"
      map.set(resource, [...(map.get(resource) ?? []), permission])
    }
    return [...map.entries()]
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([resource, items]) => ({ resource, items }))
  }, [catalog])

  const [resource, setResource] = useState<string | undefined>()
  const active = grouped.find((group) => group.resource === resource) ?? grouped[0]
  const allowed = new Set(filteredPermissions)
  const permissionRows = (active?.items ?? [])
    .filter((permission) => allowed.has(permission))
    .map((name, index) => ({ id: index + 1, name }))

  const roleColumns: DataTableColumn<Role>[] = [
    {
      key: "name",
      header: "Role",
      value: (row) => row.name,
      render: (row) => <span className="font-medium">{row.name}</span>,
    },
    {
      key: "count",
      header: "Permissions",
      value: (row) => row.permissions?.length ?? 0,
      align: "right",
    },
    {
      key: "permissions",
      header: "Granted",
      value: (row) => (row.permissions ?? []).join(" "),
      render: (row) => (
        <div className="flex flex-wrap gap-1">
          {(row.permissions ?? []).map((permission) => (
            <span
              key={permission}
              className="rounded-md bg-muted px-2 py-0.5 text-xs text-muted-foreground"
            >
              {permission}
            </span>
          ))}
        </div>
      ),
    },
  ]

  const resourceFilter = (
    <Select value={active?.resource} onValueChange={setResource}>
      <SelectTrigger className="w-56">
        <SelectValue placeholder="Select a resource" />
      </SelectTrigger>
      <SelectContent>
        {grouped.map((group) => (
          <SelectItem key={group.resource} value={group.resource}>
            {group.resource} ({group.items.length})
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )

  return (
    <div className="w-full space-y-8">
      <div>
        <h2 className="text-lg font-semibold">Access Control</h2>
        <p className="text-sm text-muted-foreground">
          Review the roles in your workspace and the permissions each one grants.
        </p>
      </div>

      <section className="space-y-3">
        <h3 className="font-medium">Roles</h3>
        <DataTable
          data={roles}
          config={{
            columns: roleColumns,
            getRowId: (row) => row.id,
            search: input,
            onSearchChange: setInput,
            searchServerSide: true,
            searchPlaceholder: "Search roles…",
            pageSize: 5,
            pageSizeOptions: [5, 10, 20],
            emptyMessage: rolesLoading ? "Loading…" : "No roles found.",
          }}
        />
      </section>

      <section className="space-y-3">
        <h3 className="font-medium">Permissions</h3>
        <DataTable
          key={active?.resource}
          data={permissionRows}
          config={{
            columns: [{ key: "name", header: "Permission", sortable: true }],
            getRowId: (row) => row.id,
            search: permissionInput,
            onSearchChange: setPermissionInput,
            searchServerSide: true,
            searchPlaceholder: "Search permissions…",
            pageSize: 10,
            pageSizeOptions: [10, 25, 50],
            emptyMessage: permissionsLoading
              ? "Loading…"
              : "No permissions found.",
          }}
          toolbar={resourceFilter}
        />
      </section>
    </div>
  )
}
