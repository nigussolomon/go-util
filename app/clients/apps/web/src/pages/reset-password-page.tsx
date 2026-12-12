"use client"

import { useState, type FormEvent } from "react"

import { useResetPasswordMutation } from "@workspace/api"
import { Button } from "@workspace/ui/components/button"
import { ContainedField } from "@workspace/ui/components/contained-field"
import { useToast } from "@workspace/ui/components/toaster"

import { useAppRoute } from "@/router"

function tokenFromLocation() {
  if (typeof window === "undefined") return ""
  return new URLSearchParams(window.location.search).get("token") ?? ""
}

export function ResetPasswordPage() {
  const toast = useToast()
  const { navigate } = useAppRoute()
  const [token, setToken] = useState(tokenFromLocation)
  const [newPassword, setNewPassword] = useState("")
  const [resetPassword, { isLoading, isSuccess }] = useResetPasswordMutation()

  async function submit(event: FormEvent) {
    event.preventDefault()
    try {
      await resetPassword({ token, newPassword }).unwrap()
      toast.success("Password reset", "You can now sign in with your new password.")
    } catch {
      toast.error("Could not reset password", "The token may be invalid or expired.")
    }
  }

  return (
    <div className="flex min-h-svh items-center justify-center p-6">
      <form onSubmit={submit} className="w-full max-w-sm space-y-5">
        <div className="space-y-1 text-center">
          <h1 className="text-2xl font-bold">Reset your password</h1>
          <p className="text-sm text-muted-foreground">
            Enter the token you received and choose a new password.
          </p>
        </div>
        <ContainedField
          id="reset-token"
          label="Reset token"
          required
          value={token}
          onChange={(event) => setToken(event.target.value)}
          placeholder="Paste your reset token"
        />
        <ContainedField
          id="new-password"
          label="New password"
          required
          password
          minLength={8}
          value={newPassword}
          onChange={(event) => setNewPassword(event.target.value)}
          placeholder="At least 8 characters"
        />
        {isSuccess ? (
          <p className="text-sm text-primary">Password updated. Sign in to continue.</p>
        ) : null}
        <Button type="submit" className="w-full" disabled={isLoading || !token || !newPassword}>
          {isLoading ? "Resetting…" : "Reset password"}
        </Button>
        <Button
          type="button"
          variant="ghost"
          className="w-full"
          onClick={() => navigate("/")}
        >
          Back to login
        </Button>
      </form>
    </div>
  )
}
