"use client"

import { useState, type FormEvent } from "react"

import { useRequestPasswordResetMutation } from "@workspace/api"
import { Button } from "@workspace/ui/components/button"
import { ContainedField } from "@workspace/ui/components/contained-field"
import { useToast } from "@workspace/ui/components/toaster"

import { useAppRoute } from "@/router"

export function ForgotPasswordPage() {
  const toast = useToast()
  const { navigate } = useAppRoute()
  const [email, setEmail] = useState("")
  const [requestReset, { isLoading, isSuccess }] = useRequestPasswordResetMutation()

  async function submit(event: FormEvent) {
    event.preventDefault()
    try {
      await requestReset({ email }).unwrap()
      toast.success("Reset link sent", "Check your email for the reset token.")
    } catch {
      toast.error("Could not request a reset", "Check the email address and try again.")
    }
  }

  return (
    <div className="flex min-h-svh items-center justify-center p-6">
      <form onSubmit={submit} className="w-full max-w-sm space-y-5">
        <div className="space-y-1 text-center">
          <h1 className="text-2xl font-bold">Forgot your password?</h1>
          <p className="text-sm text-muted-foreground">
            Enter your email and we&apos;ll send you a reset token.
          </p>
        </div>
        <ContainedField
          id="reset-email"
          label="Email"
          type="email"
          required
          value={email}
          onChange={(event) => setEmail(event.target.value)}
          placeholder="name@example.com"
        />
        {isSuccess ? (
          <p className="text-sm text-primary">
            If the account exists, a reset token has been sent.
          </p>
        ) : null}
        <Button type="submit" className="w-full" disabled={isLoading || !email}>
          {isLoading ? "Sending…" : "Send reset token"}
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
