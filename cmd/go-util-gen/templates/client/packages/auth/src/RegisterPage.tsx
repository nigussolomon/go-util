import { useEffect, useState, type FormEvent } from "react"

import {
  markSessionValid,
  useGetAuthConfigQuery,
  useRegisterMutation,
  useTelegramVerifyMutation,
  useVerifyMutation,
} from "@workspace/api"
import { Button } from "@workspace/ui/components/button"
import { ContainedField } from "@workspace/ui/components/contained-field"
import { RegisterForm } from "@workspace/ui/components/register-form"
import { useAuth } from "./context"

export function RegisterPage({ loginHref = "/" }: { loginHref?: string }) {
  const { validateSession } = useAuth()
  const [register, { isLoading: registering }] = useRegisterMutation()
  const [verify, { isLoading: verifying }] = useVerifyMutation()
  const [telegramVerify] = useTelegramVerifyMutation()
  const { data: authConfig } = useGetAuthConfigQuery()
  const [email, setEmail] = useState("")
  const [name, setName] = useState("")
  const [password, setPassword] = useState("")
  const [confirmPassword, setConfirmPassword] = useState("")
  const [code, setCode] = useState("")
  const [needsVerification, setNeedsVerification] = useState(false)
  const [error, setError] = useState("")
  const [telegramLinkToken, setTelegramLinkToken] = useState("")

  useEffect(() => {
    const telegram = (window as unknown as { Telegram?: { WebApp?: { initData?: string } } }).Telegram
    const initData = telegram?.WebApp?.initData
    if (!initData) return
    telegramVerify({ initData })
      .unwrap()
      .then((result) => {
        const token = result?.data?.linkToken
        if (token) setTelegramLinkToken(token)
      })
      .catch(() => setError("Could not verify your Telegram identity"))
  }, [telegramVerify])

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError("")
    if (password !== confirmPassword) {
      setError("Passwords do not match")
      return
    }
    try {
      const result = (await register({
        email,
        password,
        name: name || undefined,
        telegramLinkToken: telegramLinkToken || undefined,
      }).unwrap()) as {
        data?: { accessToken?: string }
      }
      // Verification is opt-in: when enabled, registration returns no tokens
      // and the user must confirm the code delivered to their identifier.
      if (result?.data?.accessToken) {
        markSessionValid()
        await validateSession()
      } else {
        setNeedsVerification(true)
      }
    } catch {
      setError("Could not create the account")
    }
  }

  async function submitCode(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError("")
    try {
      await verify({ email, code }).unwrap()
      markSessionValid()
      await validateSession()
    } catch {
      setError("Invalid or expired verification code")
    }
  }

  if (needsVerification) {
    return (
      <div className="flex min-h-svh items-center justify-center p-6">
        <form onSubmit={submitCode} className="w-full max-w-sm space-y-5">
          <div className="space-y-1 text-center">
            <h1 className="text-2xl font-bold">Verify your email</h1>
            <p className="text-sm text-muted-foreground">
              Enter the code sent to {email} to finish creating your account.
            </p>
          </div>
          <ContainedField
            id="verification-code"
            label="Verification code"
            required
            value={code}
            onChange={(event) => setCode(event.target.value)}
            placeholder="6-digit code"
          />
          {error ? <p className="text-sm text-destructive">{error}</p> : null}
          <Button type="submit" className="w-full" disabled={verifying || !code}>
            {verifying ? "Verifying…" : "Verify and sign in"}
          </Button>
          <a href={loginHref} className="block text-center text-sm underline-offset-4 hover:underline">
            Back to login
          </a>
        </form>
      </div>
    )
  }

  return (
    <div className="flex min-h-svh items-center justify-center p-6">
      <RegisterForm
        className="w-full max-w-sm"
        email={email}
        name={name}
        password={password}
        confirmPassword={confirmPassword}
        onEmailChange={setEmail}
        onNameChange={setName}
        onPasswordChange={setPassword}
        onConfirmPasswordChange={setConfirmPassword}
        error={error}
        busy={registering}
        loginHref={loginHref}
        googleEnabled={authConfig?.data?.googleEnabled ?? false}
        googleAuthUrl={telegramLinkToken
          ? `/api/auth/oauth/google?telegramLinkToken=${encodeURIComponent(telegramLinkToken)}`
          : "/api/auth/oauth/google"}
        onSubmit={submit}
      />
    </div>
  )
}
