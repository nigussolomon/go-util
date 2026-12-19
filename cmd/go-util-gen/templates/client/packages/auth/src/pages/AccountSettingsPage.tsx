"use client"

import { useEffect, useState, type FormEvent } from "react"

import {
  useListSessionsQuery,
  useLogoutAllMutation,
  useRevokeSessionMutation,
  useUpdatePasswordMutation,
  useUpdateProfileMutation,
} from "@workspace/api"
import { HugeiconsIcon } from "@hugeicons/react"
import { LogoutIcon, TrashIcon } from "@hugeicons/core-free-icons"
import { Button } from "@workspace/ui/components/button"
import { ContainedField } from "@workspace/ui/components/contained-field"
import { PhoneInput } from "@workspace/ui/components/phone-input"
import { Separator } from "@workspace/ui/components/separator"
import { Skeleton } from "@workspace/ui/components/skeleton"
import {
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from "@workspace/ui/components/tabs"
import { useToast } from "@workspace/ui/components/toaster"
import { formatDateTime, formatRelativeTime } from "@workspace/ui/lib/format"

import { useAuth } from "../context"
import { SecuritySettings } from "../SecuritySettings"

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

export function AccountSettingsPage({
  phone: phoneConfig,
  features,
}: AccountSettingsProps) {
  const { user, hasPermission, clearSession } = useAuth()
  const toast = useToast()
  const userId = user?.id ?? ""
  const canListSessions = Boolean(
    userId && features.multiSession && hasPermission("users.manage"),
  )

  const [name, setName] = useState(user?.name ?? "")
  const [email, setEmail] = useState(user?.email ?? "")
  const [phone, setPhone] = useState(user?.phone ?? "")
  const [currentPassword, setCurrentPassword] = useState("")
  const [newPassword, setNewPassword] = useState("")

  const [updateProfile, { isLoading: savingProfile }] = useUpdateProfileMutation()
  const [updatePassword, { isLoading: savingPassword }] = useUpdatePasswordMutation()
  const [logoutAll, { isLoading: loggingOutAll }] = useLogoutAllMutation()
  const [revokeSession, { isLoading: revoking }] = useRevokeSessionMutation()
  const { data: sessions, isLoading: sessionsLoading } = useListSessionsQuery(userId, {
    skip: !canListSessions,
  })

  useEffect(() => {
    setName(user?.name ?? "")
    setEmail(user?.email ?? "")
    setPhone(user?.phone ?? "")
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
      clearSession()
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
          Manage your profile, security and sessions.
        </p>
      </div>

      <Tabs defaultValue="profile">
        <TabsList>
          <TabsTrigger value="profile">Profile</TabsTrigger>
          <TabsTrigger value="security">Security</TabsTrigger>
          {features.multiSession ? (
            <TabsTrigger value="sessions">Sessions</TabsTrigger>
          ) : null}
        </TabsList>

        <TabsContent value="profile" className="space-y-4 pt-4">
          <div className="space-y-1">
            <h3 className="font-medium">Profile</h3>
            <p className="text-sm text-muted-foreground">
              Update the details shown on your account.
            </p>
          </div>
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
        </TabsContent>

        <TabsContent value="security" className="space-y-6 pt-4">
          <div className="space-y-4">
            <div className="space-y-1">
              <h3 className="font-medium">Password</h3>
              <p className="text-sm text-muted-foreground">
                Use at least eight characters for the new password.
              </p>
            </div>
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
                <Button
                  type="submit"
                  disabled={savingPassword || !currentPassword || !newPassword}
                >
                  {savingPassword ? "Updating…" : "Change password"}
                </Button>
              </div>
            </form>
          </div>
          {features.mfa || features.securityQuestions || features.socialLogin ? (
            <>
              <Separator />
              <SecuritySettings
                showMfa={features.mfa ?? false}
                showQuestions={features.securityQuestions ?? false}
                showSocial={features.socialLogin ?? false}
              />
            </>
          ) : null}
        </TabsContent>

        {features.multiSession ? (
          <TabsContent value="sessions" className="space-y-4 pt-4">
            {canListSessions ? (
              <>
                <div className="space-y-1">
                  <h3 className="font-medium">Active sessions</h3>
                  <p className="text-sm text-muted-foreground">
                    Revoke a device or sign out everywhere.
                  </p>
                </div>
                <div className="space-y-2">
                  {sessionsLoading ? (
                    <Skeleton className="h-12 w-full" />
                  ) : rows.length === 0 ? (
                    <p className="text-sm text-muted-foreground">No active sessions.</p>
                  ) : (
                    rows.map((session) => (
                      <div
                        key={session.id}
                        className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border px-3 py-2"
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
              </>
            ) : (
              <div className="space-y-1">
                <h3 className="font-medium">Active sessions</h3>
                <p className="text-sm text-muted-foreground">
                  Sign out from all active devices.
                </p>
              </div>
            )}
            <div className="flex justify-end">
              <Button variant="outline" onClick={logoutEverywhere} disabled={loggingOutAll}>
                <HugeiconsIcon icon={LogoutIcon} strokeWidth={2} className="size-4" />
                {loggingOutAll ? "Signing out…" : "Sign out everywhere"}
              </Button>
            </div>
          </TabsContent>
        ) : null}
      </Tabs>
    </div>
  )
}
