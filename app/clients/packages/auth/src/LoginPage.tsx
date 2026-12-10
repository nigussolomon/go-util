import { useState, type FormEvent } from "react"
import { Button } from "@workspace/ui/components/button"
import { useAuth } from "./context"

export function LoginPage() {
  const { login } = useAuth()
  const [email, setEmail] = useState("admin@example.com")
  const [password, setPassword] = useState("")
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)

  async function onSubmit(event: FormEvent) {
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
      <form onSubmit={onSubmit} className="flex w-full max-w-sm flex-col gap-4 text-sm">
        <div>
          <h1 className="font-medium">Sign in</h1>
          <p className="text-muted-foreground">Use your go-auth account.</p>
        </div>
        <input
          aria-label="Email"
          className="rounded-md border bg-background px-3 py-2"
          value={email}
          onChange={(event) => setEmail(event.target.value)}
          type="email"
          required
        />
        <input
          aria-label="Password"
          className="rounded-md border bg-background px-3 py-2"
          value={password}
          onChange={(event) => setPassword(event.target.value)}
          type="password"
          required
        />
        {error ? <p className="text-destructive text-xs">{error}</p> : null}
        <Button type="submit" disabled={busy}>{busy ? "Signing in…" : "Sign in"}</Button>
      </form>
    </div>
  )
}
