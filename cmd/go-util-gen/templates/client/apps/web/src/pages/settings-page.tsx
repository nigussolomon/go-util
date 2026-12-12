"use client"

import { useEffect, useState, type FormEvent } from "react"

import {
  useUpdatePasswordMutation,
  useUpdateProfileMutation,
} from "@workspace/api"
import { SecuritySettings, useAuth } from "@workspace/auth"
import { Button } from "@workspace/ui/components/button"
import { ContainedField } from "@workspace/ui/components/contained-field"
import { PhoneInput } from "@workspace/ui/components/phone-input"
import { useToast } from "@workspace/ui/components/toaster"
import { Separator } from "@workspace/ui/components/separator"

import { clientConfig } from "@/config/client-config"

export function SettingsPage() {
  const toast = useToast()
  const { user } = useAuth()
  const [name, setName] = useState(user?.name ?? "")
  const [email, setEmail] = useState(user?.email ?? "")
  const [phone, setPhone] = useState("")
  const [currentPassword, setCurrentPassword] = useState("")
  const [newPassword, setNewPassword] = useState("")
  const [updateProfile, { isLoading: savingProfile }] = useUpdateProfileMutation()
  const [updatePassword, { isLoading: savingPassword }] = useUpdatePasswordMutation()

  useEffect(() => {
    setName(user?.name ?? "")
    setEmail(user?.email ?? "")
  }, [user])

  async function saveProfile(event: FormEvent) {
    event.preventDefault()
    try {
      await updateProfile({ name, email, ...(phone ? { phone } : {}) }).unwrap()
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

  return (
    <div className="w-full space-y-4">
      <div>
        <h2 className="text-lg font-semibold">Account settings</h2>
        <p className="text-sm text-muted-foreground">Manage your profile and password.</p>
      </div>
      <section className="space-y-4 rounded-lg border border-border p-5">
        <h3 className="font-medium">Profile</h3>
        <form onSubmit={saveProfile} className="grid gap-3 md:grid-cols-2">
          <ContainedField label="Name" value={name} onChange={(e) => setName(e.target.value)} placeholder="Full name" />
          <ContainedField label="Email" type="email" value={email} onChange={(e) => setEmail(e.target.value)} placeholder="name@example.com" />
          <PhoneInput
            label="Phone"
            value={phone}
            onChange={setPhone}
            defaultCountry={clientConfig.phone.defaultCountry}
            restrictCountry={clientConfig.phone.restrictCountry}
            visibleCountryCount={clientConfig.phone.visibleCountryCount}
          />
          <div className="flex items-end md:justify-end">
            <Button type="submit" disabled={savingProfile}>Save profile</Button>
          </div>
        </form>
      </section>
      <Separator />
      <SecuritySettings
        showMfa={clientConfig.features.mfa}
        showQuestions={clientConfig.features.securityQuestions}
        showSocial={clientConfig.features.socialLogin}
      />
      <section className="space-y-4 rounded-lg border border-border p-5">
        <h3 className="font-medium">Password</h3>
        <form onSubmit={savePassword} className="grid gap-3 md:grid-cols-2">
          <ContainedField label="Current password" password value={currentPassword} onChange={(e) => setCurrentPassword(e.target.value)} placeholder="********" />
          <ContainedField label="New password" password minLength={8} value={newPassword} onChange={(e) => setNewPassword(e.target.value)} placeholder="At least 8 characters" />
          <div className="flex items-end md:col-span-2 md:justify-end">
            <Button type="submit" disabled={savingPassword || !currentPassword || !newPassword}>Change password</Button>
          </div>
        </form>
      </section>
    </div>
  )
}
