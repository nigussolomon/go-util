import { useEffect, useState } from "react"

import {
  useGetAdminPermissionsQuery,
  useGetRolesQuery,
  useAssignRolePermissionsMutation,
  useRemoveRolePermissionMutation,
  type Role,
} from "@workspace/api"
import { rolePermissionsSchema } from "@workspace/schemas"
import { HugeiconsIcon } from "@hugeicons/react"
import { Input } from "@workspace/ui/components/input"
import { Delete02Icon, EyeIcon, PlusSignIcon } from "@hugeicons/core-free-icons"
import { Button } from "@workspace/ui/components/button"
import { Checkbox } from "@workspace/ui/components/checkbox"
import {
  DataTable,
  type DataTableColumn,
} from "@workspace/ui/components/data-table"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@workspace/ui/components/dialog"
import { Separator } from "@workspace/ui/components/separator"
import { RoleFormDialog } from "@/components/role-form-dialog"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@workspace/ui/components/select"

function resourcesOf(permissions: string[]) {
  return [...new Set(permissions.map((p) => p.split(".")[0] || "other"))].sort()
}

export function AccessControlPage() {
  const [input, setInput] = useState("")
  const [search, setSearch] = useState("")
  const [permissionInput, setPermissionInput] = useState("")
  const [permissionSearch, setPermissionSearch] = useState("")
  const [resource, setResource] = useState<string | undefined>()
  const [selectedRole, setSelectedRole] = useState<Role | null>(null)
  const [roleResource, setRoleResource] = useState<string | undefined>()
  const [roleFormOpen, setRoleFormOpen] = useState(false)
  const [showAdd, setShowAdd] = useState(false)
  const [newPermissions, setNewPermissions] = useState<string[]>([])
  const [addSearch, setAddSearch] = useState("")
  const [addResource, setAddResource] = useState<string | undefined>()
  const [removePermission] = useRemoveRolePermissionMutation()
  const [assignPermissionsMutation] = useAssignRolePermissionsMutation()

  async function removeRolePermission(permission: string) {
    if (!selectedRole) return
    await removePermission({
      roleId: selectedRole.id,
      permission,
    }).unwrap()
    setSelectedRole((current) =>
      current
        ? {
            ...current,
            permissions: current.permissions?.filter((item) => item !== permission),
          }
        : current,
    )
  }

  useEffect(() => {
    setShowAdd(false)
    setNewPermissions([])
    setAddSearch("")
    setAddResource(undefined)
  }, [selectedRole])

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
    useGetAdminPermissionsQuery({
      q: permissionSearch || undefined,
      resource: resource || undefined,
    })

  const roles = rolesData?.data ?? []
  const resources = resourcesOf(catalogData?.data ?? [])
  const permissionRows = (permissionsData?.data ?? []).map((name, index) => ({
    id: index + 1,
    name,
  }))

  const roleResources = resourcesOf(selectedRole?.permissions ?? [])
  const activeRoleResource = roleResource ?? "all"
  const rolePermissions = (selectedRole?.permissions ?? []).filter((permission) =>
    activeRoleResource === "all"
      ? true
      : permission.startsWith(`${activeRoleResource}.`),
  )

  const granted = selectedRole?.permissions ?? []
  const availablePermissions = (catalogData?.data ?? []).filter(
    (permission) =>
      !granted.includes(permission) &&
      (addResource ? permission.startsWith(`${addResource}.`) : true) &&
      permission.toLowerCase().includes(addSearch.trim().toLowerCase()),
  )

  async function assignPermissions() {
    if (!selectedRole) return
    const payload = rolePermissionsSchema.safeParse({
      permissions: newPermissions,
    })
    if (!payload.success) return
    await assignPermissionsMutation({
      roleId: selectedRole.id,
      permissions: payload.data.permissions,
    }).unwrap()
    setSelectedRole((current) =>
      current
        ? { ...current, permissions: [...granted, ...newPermissions] }
        : current,
    )
    setNewPermissions([])
    setShowAdd(false)
  }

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
      key: "granted",
      header: "Granted",
      value: (row) => (row.permissions ?? []).join(" "),
      render: (row) => (
        <Button
          variant="ghost"
          size="icon"
          title={`View ${row.name} permissions`}
          aria-label={`View ${row.name} permissions`}
          onClick={() => {
            setRoleResource(undefined)
            setSelectedRole(row)
          }}
        >
          <HugeiconsIcon icon={EyeIcon} strokeWidth={2} className="size-4" />
        </Button>
      ),
    },
  ]

  return (
    <div className="w-full space-y-8">
      <div>
        <h2 className="text-lg font-semibold">Access Control</h2>
        <p className="text-sm text-muted-foreground">
          Review the roles in your workspace and the permissions each one grants.
        </p>
      </div>

      <section className="space-y-3">
        <div className="flex items-center justify-between gap-3">
          <h3 className="font-medium">Roles</h3>
          <Button variant="outline" onClick={() => setRoleFormOpen(true)}>
            <HugeiconsIcon icon={PlusSignIcon} strokeWidth={2} className="size-4" />
            Add role
          </Button>
        </div>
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
          key={resource}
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
          toolbar={
            <Select value={resource} onValueChange={setResource}>
              <SelectTrigger className="w-56">
                <SelectValue placeholder="All resources" />
              </SelectTrigger>
              <SelectContent>
                {resources.map((item) => (
                  <SelectItem key={item} value={item}>
                    {item}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          }
        />
      </section>

      <Dialog
        open={selectedRole !== null}
        onOpenChange={(open) => {
          if (!open) setSelectedRole(null)
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{selectedRole?.name} permissions</DialogTitle>
            <DialogDescription>
              Permissions granted to this role.
            </DialogDescription>
          </DialogHeader>
          {roleResources.length > 0 ? (
            <Select value={activeRoleResource} onValueChange={setRoleResource}>
              <SelectTrigger className="w-56">
                <SelectValue placeholder="Select a resource" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">All resources</SelectItem>
                {roleResources.map((item) => (
                  <SelectItem key={item} value={item}>
                    {item}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          ) : null}
          <div className="max-h-72 overflow-y-auto">
            {rolePermissions.map((permission, index) => (
              <div key={permission}>
                {index > 0 ? <Separator /> : null}
                <div className="flex items-center justify-between gap-2 py-1.5">
                  <p className="text-sm">{permission}</p>
                  <Button
                    variant="ghost"
                    size="icon"
                    className="size-7 shrink-0 text-muted-foreground hover:text-destructive"
                    title={`Remove ${permission}`}
                    aria-label={`Remove ${permission}`}
                    onClick={() => void removeRolePermission(permission)}
                  >
                    <HugeiconsIcon icon={Delete02Icon} strokeWidth={2} className="size-4" />
                  </Button>
                </div>
              </div>
            ))}
          </div>

          <div className="space-y-3 pt-1">
            <Separator />
            <Button
              variant="outline"
              className="w-full"
              onClick={() => setShowAdd((value) => !value)}
            >
              <HugeiconsIcon icon={PlusSignIcon} strokeWidth={2} className="size-4" />
              {showAdd ? "Cancel" : "Add permissions"}
            </Button>
            {showAdd ? (
              <div className="space-y-3">
                <div className="flex flex-wrap items-center gap-2">
                  <Input
                    value={addSearch}
                    onChange={(event) => setAddSearch(event.target.value)}
                    placeholder="Search available…"
                    className="h-8 min-w-40 flex-1"
                  />
                  <Select value={addResource} onValueChange={setAddResource}>
                    <SelectTrigger className="h-8 w-40">
                      <SelectValue placeholder="All resources" />
                    </SelectTrigger>
                    <SelectContent>
                      {resources.map((item) => (
                        <SelectItem key={item} value={item}>
                          {item}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                <div className="max-h-40 space-y-2 overflow-y-auto rounded-lg border p-3">
                  {availablePermissions.map((permission) => (
                    <label key={permission} className="flex items-center gap-2 text-sm">
                      <Checkbox
                        checked={newPermissions.includes(permission)}
                        onCheckedChange={(checked) =>
                          setNewPermissions((current) =>
                            checked
                              ? [...current, permission]
                              : current.filter((item) => item !== permission),
                          )
                        }
                      />
                      {permission}
                    </label>
                  ))}
                  {availablePermissions.length === 0 ? (
                    <p className="text-xs text-muted-foreground">Nothing left to add.</p>
                  ) : null}
                </div>
                <Button
                  size="sm"
                  disabled={newPermissions.length === 0}
                  onClick={() => void assignPermissions()}
                >
                  Assign {newPermissions.length} permission
                  {newPermissions.length === 1 ? "" : "s"}
                </Button>
              </div>
            ) : null}
          </div>
        </DialogContent>
      </Dialog>

      <RoleFormDialog open={roleFormOpen} onOpenChange={setRoleFormOpen} />
    </div>
  )
}
