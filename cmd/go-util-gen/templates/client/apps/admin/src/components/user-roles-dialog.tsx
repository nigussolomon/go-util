import { useEffect, useState } from "react"

import {
  useAssignUserRoleMutation,
  useGetRolesQuery,
  useGetUserRolesQuery,
  useRemoveUserRoleMutation,
  type AdminUser,
} from "@workspace/api"
import { userRolesSchema } from "@workspace/schemas"
import { Button } from "@workspace/ui/components/button"
import { Checkbox } from "@workspace/ui/components/checkbox"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@workspace/ui/components/dialog"

export function UserRolesDialog({
  user,
  open,
  onOpenChange,
}: {
  user?: AdminUser | null
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const [selected, setSelected] = useState<number[]>([])
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)
  const { data: allRoles } = useGetRolesQuery(undefined, { skip: !open })
  const { data: assigned } = useGetUserRolesQuery(user?.id ?? 0, {
    skip: !open || !user,
  })
  const [assignRole] = useAssignUserRoleMutation()
  const [removeRole] = useRemoveUserRoleMutation()

  const roles = (allRoles?.data ?? []).filter((role) => role.type !== "api")
  const current = (assigned?.data ?? []).map((role) => role.id)

  useEffect(() => {
    if (open) setSelected(current)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, assigned])

  async function save() {
    if (!user) return
    setBusy(true)
    setError("")
    const payload = userRolesSchema.safeParse({ roleIds: selected })
    if (!payload.success) {
      setError(payload.error.issues[0]?.message ?? "Invalid role selection")
      setBusy(false)
      return
    }
    try {
      for (const roleId of payload.data.roleIds.filter((id) => !current.includes(id))) {
        await assignRole({ userId: user.id, roleId }).unwrap()
      }
      for (const roleId of current.filter((id) => !payload.data.roleIds.includes(id))) {
        await removeRole({ userId: user.id, roleId }).unwrap()
      }
      onOpenChange(false)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Could not update roles")
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Roles for {user?.name ?? user?.email}</DialogTitle>
          <DialogDescription>
            Choose the roles this account should have.
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-2">
          {roles.map((role) => (
            <label key={role.id} className="flex items-center gap-2 text-sm">
              <Checkbox
                checked={selected.includes(role.id)}
                onCheckedChange={(checked) =>
                  setSelected((currentIds) =>
                    checked
                      ? [...currentIds, role.id]
                      : currentIds.filter((id) => id !== role.id),
                  )
                }
              />
              {role.name}
            </label>
          ))}
          {roles.length === 0 ? (
            <p className="text-sm text-muted-foreground">No roles available.</p>
          ) : null}
        </div>
        {error ? <p className="text-sm text-destructive">{error}</p> : null}
        <div className="flex justify-end gap-2">
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button onClick={() => void save()} disabled={busy}>
            {busy ? "Saving…" : "Save roles"}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}
