import { useEffect, useState, type FormEvent } from "react"

import {
  useCreateRoleMutation,
  useGetAdminPermissionsQuery,
} from "@workspace/api"
import { createRoleSchema } from "@workspace/schemas"
import { Button } from "@workspace/ui/components/button"
import { Checkbox } from "@workspace/ui/components/checkbox"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@workspace/ui/components/dialog"
import { ContainedField } from "@workspace/ui/components/contained-field"
import { ContainedSelect } from "@workspace/ui/components/contained-select"
import { Label } from "@workspace/ui/components/label"
import { Separator } from "@workspace/ui/components/separator"

export function RoleFormDialog({
  open,
  onOpenChange,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const [name, setName] = useState("")
  const [description, setDescription] = useState("")
  const [roleType, setRoleType] = useState("user")
  const [permissions, setPermissions] = useState<string[]>([])
  const [error, setError] = useState("")
  const [fieldErrors, setFieldErrors] = useState<Record<string, string[]>>({})
  const [busy, setBusy] = useState(false)
  const [createRole] = useCreateRoleMutation()
  const { data } = useGetAdminPermissionsQuery()
  const catalog = data?.data ?? []

  useEffect(() => {
    if (!open) return
    setName("")
    setDescription("")
    setRoleType("user")
    setPermissions([])
    setError("")
    setFieldErrors({})
  }, [open])

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setBusy(true)
    setError("")
    setFieldErrors({})
    const payload = createRoleSchema.safeParse({ name, permissions, type: roleType, description })
    if (!payload.success) {
      setFieldErrors(payload.error.flatten().fieldErrors as Record<string, string[]>)
      setBusy(false)
      return
    }
    try {
      await createRole(payload.data).unwrap()
      onOpenChange(false)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Could not create role")
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Create role</DialogTitle>
          <DialogDescription>
            Name the role and choose the permissions it grants.
          </DialogDescription>
        </DialogHeader>
        <form onSubmit={submit} noValidate className="space-y-4">
          <div className="space-y-1.5">
            <ContainedField
              id="role-name"
              label="Role name"
              required
              value={name}
              onChange={(event) => setName(event.target.value)}
              placeholder="auditor"
            />
            {fieldErrors.name?.[0] ? (
              <p className="text-xs text-destructive">{fieldErrors.name[0]}</p>
            ) : null}
          </div>
          <ContainedField
            id="role-description"
            label="Description"
            value={description}
            onChange={(event) => setDescription(event.target.value)}
            placeholder="What this role is for"
          />
          <ContainedSelect
            label="Role type"
            value={roleType}
            onValueChange={setRoleType}
            options={[
              { value: "system", label: "System — administrative users" },
              { value: "user", label: "User — regular assignments" },
              { value: "api", label: "API — API keys only" },
            ]}
          />
          <div className="space-y-2">
            <Label>Permissions</Label>
            <div className="max-h-52 space-y-1.5 overflow-y-auto rounded-lg border p-3">
              {catalog.map((permission) => (
                <label key={permission} className="flex items-center gap-2 text-sm">
                  <Checkbox
                    checked={permissions.includes(permission)}
                    onCheckedChange={(checked) =>
                      setPermissions((current) =>
                        checked
                          ? [...current, permission]
                          : current.filter((item) => item !== permission),
                      )
                    }
                  />
                  {permission}
                </label>
              ))}
              {catalog.length === 0 ? (
                <p className="text-xs text-muted-foreground">
                  No permissions available.
                </p>
              ) : null}
            </div>
          </div>
          {error ? <p className="text-sm text-destructive">{error}</p> : null}
          <Separator />
          <div className="flex justify-end gap-2">
            <Button
              type="button"
              variant="outline"
              onClick={() => onOpenChange(false)}
            >
              Cancel
            </Button>
            <Button type="submit" disabled={busy}>
              {busy ? "Creating…" : "Create role"}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}
