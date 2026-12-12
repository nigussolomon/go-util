function FieldError({ message }: { message?: string }) {
  return message ? <p className="text-xs text-destructive">{message}</p> : null
}

import { useEffect, useState, type FormEvent } from "react"

import {
  useCreateUserMutation,
  useUpdateUserMutation,
  type AdminUser,
} from "@workspace/api"
import { createUserSchema, updateUserSchema } from "@workspace/schemas"
import { Button } from "@workspace/ui/components/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@workspace/ui/components/dialog"
import { ContainedField } from "@workspace/ui/components/contained-field"
import { PhoneInput } from "@workspace/ui/components/phone-input"

import { clientConfig } from "@/config/client-config"

export function UserFormDialog({
  user,
  open,
  onOpenChange,
}: {
  user?: AdminUser | null
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const [email, setEmail] = useState("")
  const [name, setName] = useState("")
  const [phone, setPhone] = useState("")
  const [password, setPassword] = useState("")
  const [error, setError] = useState("")
  const [fieldErrors, setFieldErrors] = useState<Record<string, string[]>>({})
  const [busy, setBusy] = useState(false)
  const [createUser] = useCreateUserMutation()
  const [updateUser] = useUpdateUserMutation()

  useEffect(() => {
    setEmail(user?.email ?? "")
    setName(user?.name ?? "")
    setPhone(user?.phone ?? "")
    setPassword("")
    setError("")
    setFieldErrors({})
  }, [user, open])

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setBusy(true)
    setError("")
    setFieldErrors({})
    const payload = user
      ? updateUserSchema.safeParse({ name, phone })
      : createUserSchema.safeParse({ email, name, password, phone })
    if (!payload.success) {
      setFieldErrors(payload.error.flatten().fieldErrors as Record<string, string[]>)
      setBusy(false)
      return
    }
    try {
      if (user) {
        await updateUser({ id: user.id, body: payload.data }).unwrap()
      } else {
        await createUser(payload.data).unwrap()
      }
      onOpenChange(false)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Could not save user")
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{user ? "Edit user" : "Create user"}</DialogTitle>
          <DialogDescription>
            {user
              ? "Update the account details."
              : "Add a new account to your workspace."}
          </DialogDescription>
        </DialogHeader>
        <form onSubmit={submit} noValidate className="space-y-4">
          {!user ? (
            <div className="space-y-1.5">
              <ContainedField
                id="user-email"
                label="Email"
                required
                type="email"
                placeholder="name@example.com"
                value={email}
                onChange={(event) => setEmail(event.target.value)}
              />
              <FieldError message={fieldErrors.email?.[0]} />
            </div>
          ) : null}
          <div className="space-y-1.5">
            <ContainedField
              id="user-name"
              label="Name"
              required
              placeholder="Full name"
              value={name}
              onChange={(event) => setName(event.target.value)}
            />
            <FieldError message={fieldErrors.name?.[0]} />
          </div>
          <div className="space-y-1.5">
            <PhoneInput
              id="user-phone"
              label="Phone"
              value={phone}
              onChange={setPhone}
              defaultCountry={clientConfig.phone.defaultCountry}
              restrictCountry={clientConfig.phone.restrictCountry}
              visibleCountryCount={clientConfig.phone.visibleCountryCount}
            />
            <FieldError message={fieldErrors.phone?.[0]} />
          </div>
          {!user ? (
            <div className="space-y-1.5">
              <ContainedField
                id="user-password"
                label="Password"
                required
                password
                placeholder="At least 8 characters"
                minLength={8}
                value={password}
                onChange={(event) => setPassword(event.target.value)}
              />
              <FieldError message={fieldErrors.password?.[0]} />
            </div>
          ) : null}
          {error ? <p className="text-sm text-destructive">{error}</p> : null}
          <div className="flex justify-end gap-2">
            <Button
              type="button"
              variant="outline"
              onClick={() => onOpenChange(false)}
            >
              Cancel
            </Button>
            <Button type="submit" disabled={busy}>
              {busy ? "Saving…" : user ? "Save changes" : "Create user"}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}
