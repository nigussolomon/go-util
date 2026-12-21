import { useEffect, useState, type FormEvent } from "react"

import { Button } from "@workspace/ui/components/button"
import { ContainedField } from "@workspace/ui/components/contained-field"
import {
  markSessionValid,
  useGetAuthConfigQuery,
  useTelegramLoginMutation,
} from "@workspace/api"
import { LoginForm } from "@workspace/ui/components/login-form"
import { useAuth } from "./context"

export function LoginPage({ forgotPasswordHref }: { forgotPasswordHref?: string } = {}) {
  const { login, mfaRequired, mfaIdentifier, completeMfa, cancelMfa, validateSession } = useAuth()
  const { data: authConfig } = useGetAuthConfigQuery()
  const [telegramLogin] = useTelegramLoginMutation()
  const [email, setEmail] = useState("")
  const [password, setPassword] = useState("")
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)
  const [code, setCode] = useState("")

  useEffect(() => {
    if (!authConfig?.data?.telegramEnabled) return
    const telegram = (window as unknown as { Telegram?: { WebApp?: { initData?: string } } }).Telegram
    const initData = telegram?.WebApp?.initData
    if (!initData) return
    telegramLogin({ initData })
      .unwrap()
      .then(async (result) => {
        if (result?.data?.accessToken) {
          markSessionValid()
          await validateSession()
        }
      })
      .catch(() => undefined)
  }, [authConfig?.data?.telegramEnabled, telegramLogin, validateSession])

  async function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setBusy(true)
    setError("")
    try {
      await login(email, password)
    } catch {
      setError("Invalid email or password")
    } finally {
      setBusy(false)
    }
  }

  async function onSubmitCode(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setBusy(true)
    setError("")
    try {
      await completeMfa(mfaIdentifier, code)
    } catch {
      setError("Invalid or expired code")
    } finally {
      setBusy(false)
    }
  }

  if (mfaRequired) {
    return (
      <div className="flex min-h-svh items-center justify-center p-6">
        <form onSubmit={onSubmitCode} className="w-full max-w-sm space-y-5">
          <div className="space-y-1 text-center">
            <h1 className="text-2xl font-bold">Two-factor verification</h1>
            <p className="text-sm text-muted-foreground">
              Enter the code sent via {authConfig?.data?.otpChannel ?? "email"} to {mfaIdentifier}
            </p>
          </div>
          <ContainedField
            id="mfa-code"
            label="Verification code"
            required
            value={code}
            onChange={(event) => setCode(event.target.value)}
            placeholder="6-digit code"
            inputMode="numeric"
          />
          {error ? <p className="text-sm text-destructive">{error}</p> : null}
          <Button type="submit" className="w-full" disabled={busy || !code}>
            {busy ? "Verifying…" : "Verify and sign in"}
          </Button>
          <Button type="button" variant="ghost" className="w-full" onClick={cancelMfa}>
            Back to login
          </Button>
          <a
            href="/recover-mfa"
            className="block text-center text-sm text-muted-foreground underline-offset-4 hover:underline"
          >
            Lost access to your code?
          </a>
        </form>
      </div>
    )
  }

  return (
    <div className="flex min-h-svh items-center justify-center p-6">
      <LoginForm
        className="w-full max-w-sm"
        email={email}
        password={password}
        onEmailChange={setEmail}
        onPasswordChange={setPassword}
        error={error}
        busy={busy}
        forgotPasswordHref={forgotPasswordHref}
        googleEnabled={authConfig?.data?.googleEnabled ?? false}
        onSubmit={onSubmit}
      />
    </div>
  )
}
