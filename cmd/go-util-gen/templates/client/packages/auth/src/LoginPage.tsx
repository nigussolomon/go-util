import { useState, type FormEvent } from "react"
import { LoginForm } from "@workspace/ui/components/login-form"
import { useAuth } from "./context"

export function LoginPage({ forgotPasswordHref }: { forgotPasswordHref?: string } = {}) {
  const { login } = useAuth()
  const [email, setEmail] = useState("admin@example.com")
  const [password, setPassword] = useState("")
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)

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
        onSubmit={onSubmit}
      />
    </div>
  )
}
