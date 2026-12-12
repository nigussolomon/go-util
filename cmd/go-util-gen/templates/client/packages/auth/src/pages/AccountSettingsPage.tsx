"use client"

import { useEffect, useState, type FormEvent } from "react"

import {
  useListSessionsQuery,
  useLogoutAllMutation,
  useRevokeSessionMutation,
  useUpdatePasswordMutation,
  useUpdateProfileMutation,
} from "@workspace/api"
import { useAuth } from "../context"
import { SecuritySettings } from "../SecuritySettings"
import { HugeiconsIcon } from "@hugeicons/react"
import { LogoutIcon, TrashIcon } from "@hugeicons/core-free-icons"
import { Button } from "@workspace/ui/components/button"
import { ContainedField } from "@workspace/ui/components/contained-field"
import { PhoneInput } from "@workspace/ui/components/phone-input"
import { Separator } from "@workspace/ui/components/separator"
import { Skeleton } from "@workspace/ui/components/skeleton"
import { useToast } from "@workspace/ui/components/toaster"
import { formatDateTime, formatRelativeTime } from "@workspace/ui/lib/format"

function Section({
  title,
  description,
  children,
}: {
  title: string
  description: string
  children: React.ReactNode
}) {
  return (
    <section className="space-y-4 rounded-lg border border-border p-5">
      <div className="space-y-1">
        <h2 className="text-base font-semibold">{title}</h2>
        <p className="text-sm text-muted-foreground">{description}</p>
      </div>
      {children}
    </section>
  )
}

export type AccountSettingsProps = {
  phone: {
    defaultCountry: string
    visibleCountryCount: number
    restrictCountry: string | null
  }
  features: {
    mfa?: boolean
    securityQuestions?: boolean
    socialLogin?: boolean
    multiSession?: boolean
  }
}

export function AccountSettingsPage({ phone: phoneConfig, features }: AccountSettingsProps) {
  const { user } = useAuth()
  const toast = useToast()
  const userId = user?.id ?? ""

  const [name, setName] = useState(user?.name ?? "")
  const [email, setEmail] = useState(user?.email ?? "")
  const [phone, setPhone] = useState("")
  const [currentPassword, setCurrentPassword] = useState("")
  const [newPassword, setNewPassword] = useState("")

  const [updateProfile, { isLoading: savingProfile }] = useUpdateProfileMutation()
  const [updatePassword, { isLoading: savingPassword }] = useUpdatePasswordMutation()
  const [logoutAll, { isLoading: loggingOutAll }] = useLogoutAllMutation()
  const [revokeSession, { isLoading: revoking }] = useRevokeSessionMutation()
  const { data: sessions, isLoading: sessionsLoading } = useListSessionsQuery(userId, {
    skip: !userId,
  })

  useEffect(() => {
    setName(user?.name ?? "")
    setEmail(user?.email ?? "")
  }, [user])

  async function saveProfile(event: FormEvent) {
    event.preventDefault()
    try {
      await updateProfile({
        name,
        email,
        ...(phone ? { phone } : {}),
      }).unwrap()
      toast.success("Profile updated")
    } catch {
      toast.error("Could not update profile")
    }
  }

  async function savePassword(event: FormEvent) {
    event.preventDefault()
    try {
      await updatePassword({ currentPassword, newPassword }).unwrap()
      setCurrentPassword("")
      setNewPassword("")
      toast.success("Password changed")
    } catch {
      toast.error("Could not change password")
    }
  }

  async function revoke(sessionId: string) {
    try {
      await revokeSession({ userId, sessionId }).unwrap()
      toast.success("Session revoked")
    } catch {
      toast.error("Could not revoke session")
    }
  }

  async function logoutEverywhere() {
    try {
      await logoutAll().unwrap()
      toast.success("Signed out of all devices")
    } catch {
      toast.error("Could not sign out other devices")
    }
  }

  const rows = sessions?.data ?? []

  return (
    <div className="w-full space-y-4">
      <div>
        <h2 className="text-lg font-semibold">Account settings</h2>
        <p className="text-sm text-muted-foreground">
          Manage your profile and password.
        </p>
      </div>

      <Section
        title="Profile"
        description="Update the details shown on your account."
      >
        <form onSubmit={saveProfile} className="grid gap-3 md:grid-cols-2">
          <ContainedField
            label="Name"
            value={name}
            onChange={(event) => setName(event.target.value)}
            placeholder="Full name"
          />
          <ContainedField
            label="Email"
            type="email"
            value={email}
            onChange={(event) => setEmail(event.target.value)}
            placeholder="name@example.com"
          />
          <PhoneInput
            label="Phone"
            value={phone}
            onChange={setPhone}
            defaultCountry={phoneConfig.defaultCountry}
            restrictCountry={phoneConfig.restrictCountry}
            visibleCountryCount={phoneConfig.visibleCountryCount}
          />
          <div className="flex items-end md:justify-end">
            <Button type="submit" disabled={savingProfile}>
              {savingProfile ? "Saving…" : "Save profile"}
            </Button>
          </div>
        </form>
      </Section>

      <Section
        title="Password"
        description="Use at least eight characters for the new password."
      >
        <form onSubmit={savePassword} className="grid gap-3 md:grid-cols-2">
          <ContainedField
            label="Current password"
            password
            value={currentPassword}
            onChange={(event) => setCurrentPassword(event.target.value)}
            placeholder="********"
          />
          <ContainedField
            label="New password"
            password
            value={newPassword}
            onChange={(event) => setNewPassword(event.target.value)}
            placeholder="At least 8 characters"
            minLength={8}
          />
          <div className="flex items-end md:col-span-2 md:justify-end">
            <Button type="submit" disabled={savingPassword || !currentPassword || !newPassword}>
              {savingPassword ? "Updating…" : "Change password"}
            </Button>
          </div>
        </form>
      </Section>

      {features.mfa || features.securityQuestions ? (
        <SecuritySettings
          showMfa={features.mfa ?? false}
          showQuestions={features.securityQuestions ?? false}
          showSocial={features.socialLogin ?? false}
        />
      ) : null}
      {features.multiSession ? (
        <Section
          title="Active sessions"
          description="Revoke a device or sign out everywhere."
        >
          <div className="space-y-2">
            {sessionsLoading ? (
              <Skeleton className="h-12 w-full" />
            ) : rows.length === 0 ? (
              <p className="text-sm text-muted-foreground">No active sessions.</p>
            ) : (
              rows.map((session) => (
                <div
                  key={session.id}
                  className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border px-3 py-2"
                >
                  <div className="min-w-0 text-sm">
                    <p className="font-mono text-xs">{session.id.slice(0, 12)}…</p>
                    <p className="text-xs text-muted-foreground">
                      Started {formatDateTime(session.createdAt)} ·{" "}
                      {formatRelativeTime(session.lastUsedAt ?? session.createdAt)}
                    </p>
                  </div>
                  <Button
                    variant="outline"
                    size="icon-sm"
                    title="Revoke session"
                    disabled={revoking}
                    onClick={() => revoke(session.id)}
                  >
                    <HugeiconsIcon icon={TrashIcon} strokeWidth={2} className="size-4" />
                  </Button>
                </div>
              ))
            )}
          </div>
          <Separator />
          <div className="flex justify-end">
            <Button variant="outline" onClick={logoutEverywhere} disabled={loggingOutAll}>
              <HugeiconsIcon icon={LogoutIcon} strokeWidth={2} className="size-4" />
              {loggingOutAll ? "Signing out…" : "Sign out everywhere"}
            </Button>
          </div>
        </Section>
      ) : null}
    </div>
  )
}
