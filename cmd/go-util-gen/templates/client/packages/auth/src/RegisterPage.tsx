import { useState, type FormEvent } from "react"

import { useRegisterMutation } from "@workspace/api"
import { RegisterForm } from "@workspace/ui/components/register-form"
import { useAuth } from "./context"

export function RegisterPage({ loginHref = "/" }: { loginHref?: string }) {
  const { login } = useAuth()
  const [register, { isLoading }] = useRegisterMutation()
  const [email, setEmail] = useState("")
  const [name, setName] = useState("")
  const [password, setPassword] = useState("")
  const [confirmPassword, setConfirmPassword] = useState("")
  const [error, setError] = useState("")

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError("")
    if (password !== confirmPassword) {
      setError("Passwords do not match")
      return
    }
    try {
      await register({ email, password, name: name || undefined }).unwrap()
      await login(email, password)
    } catch {
      setError("Could not create the account")
    }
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
        busy={isLoading}
        loginHref={loginHref}
        onSubmit={submit}
      />
    </div>
  )
}
