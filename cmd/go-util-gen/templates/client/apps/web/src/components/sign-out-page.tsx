import { useEffect, useRef, useState } from "react"

import { useAuth } from "@workspace/auth"
import { Button } from "@workspace/ui/components/button"

export function SignOutPage({ onSignedIn }: { onSignedIn: () => void }) {
  const { logout } = useAuth()
  const [done, setDone] = useState(false)
  const started = useRef(false)

  useEffect(() => {
    if (started.current) return
    started.current = true
    void logout()
      .catch(() => undefined)
      .finally(() => setDone(true))
  }, [logout])

  return (
    <div className="flex min-h-svh items-center justify-center p-6">
      <div className="flex w-full max-w-sm flex-col items-center gap-3 text-center">
        <h1 className="text-2xl font-bold">
          {done ? "You have been signed out" : "Signing out…"}
        </h1>
        <p className="text-sm text-balance text-muted-foreground">
          {done
            ? "Your session cookie has been cleared. You can sign in again at any time."
            : "Clearing your session…"}
        </p>
        {done ? (
          <Button className="mt-2 w-full" onClick={onSignedIn}>
            Sign in again
          </Button>
        ) : null}
      </div>
    </div>
  )
}
