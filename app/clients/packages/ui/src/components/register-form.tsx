import type { ComponentProps, FormEvent } from "react"
import { cn } from "cn"

import { Button } from "@workspace/ui/components/button"
import { ContainedField } from "@workspace/ui/components/contained-field"
import { FieldGroup } from "@workspace/ui/components/field"

type RegisterFormProps = ComponentProps<"form"> & {
  email: string
  name: string
  password: string
  confirmPassword: string
  onEmailChange: (value: string) => void
  onNameChange: (value: string) => void
  onPasswordChange: (value: string) => void
  onConfirmPasswordChange: (value: string) => void
  error?: string
  busy?: boolean
  loginHref?: string
}

export function RegisterForm({
  className,
  email,
  name,
  password,
  confirmPassword,
  onEmailChange,
  onNameChange,
  onPasswordChange,
  onConfirmPasswordChange,
  error,
  busy,
  loginHref = "/",
  onSubmit,
  ...formProps
}: RegisterFormProps) {
  function submit(event: FormEvent<HTMLFormElement>) {
    if (password !== confirmPassword) {
      event.preventDefault()
      return
    }
    onSubmit?.(event as unknown as Parameters<NonNullable<typeof onSubmit>>[0])
  }

  return (
    <form {...formProps} className={cn("flex flex-col gap-6", className)} onSubmit={submit}>
      <FieldGroup>
        <div className="flex flex-col items-center gap-1 text-center">
          <h1 className="text-2xl font-bold">Create your account</h1>
          <p className="text-sm text-balance text-muted-foreground">
            Enter your details to get started.
          </p>
        </div>
        <ContainedField
          id="register-name"
          label="Name"
          value={name}
          onChange={(event) => onNameChange(event.target.value)}
          placeholder="Full name"
        />
        <ContainedField
          id="register-email"
          label="Email"
          type="email"
          required
          value={email}
          onChange={(event) => onEmailChange(event.target.value)}
          placeholder="name@example.com"
        />
        <ContainedField
          id="register-password"
          label="Password"
          password
          required
          minLength={8}
          value={password}
          onChange={(event) => onPasswordChange(event.target.value)}
          placeholder="At least 8 characters"
        />
        <ContainedField
          id="register-confirm"
          label="Confirm password"
          password
          required
          minLength={8}
          value={confirmPassword}
          onChange={(event) => onConfirmPasswordChange(event.target.value)}
          placeholder="Repeat your password"
        />
        {password !== confirmPassword && confirmPassword ? (
          <p className="text-sm text-destructive">Passwords do not match.</p>
        ) : null}
        {error ? <p className="text-sm text-destructive">{error}</p> : null}
        <Button type="submit" disabled={busy}>
          {busy ? "Creating…" : "Create account"}
        </Button>
        <a href={loginHref} className="text-center text-sm text-muted-foreground underline-offset-4 hover:underline">
          Already have an account? Sign in
        </a>
      </FieldGroup>
    </form>
  )
}
