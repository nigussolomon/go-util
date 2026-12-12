import type { ComponentProps } from "react"
import { cn } from "cn"

import { Button, buttonVariants } from "@workspace/ui/components/button"
import { Field, FieldGroup } from "@workspace/ui/components/field"
import { ContainedField } from "@workspace/ui/components/contained-field"
import { HugeiconsIcon } from "@hugeicons/react"
import { GoogleIcon } from "@hugeicons/core-free-icons"

type LoginFormProps = ComponentProps<"form"> & {
  email: string
  password: string
  onEmailChange: (value: string) => void
  onPasswordChange: (value: string) => void
  error?: string
  busy?: boolean
  forgotPasswordHref?: string
  googleEnabled?: boolean
  googleAuthUrl?: string
}

export function LoginForm({
  className,
  email,
  password,
  onEmailChange,
  onPasswordChange,
  error,
  busy,
  forgotPasswordHref = "#",
  googleEnabled = false,
  googleAuthUrl = "/api/auth/oauth/google",
  ...props
}: LoginFormProps) {
  return (
    <form className={cn("flex flex-col gap-6", className)} {...props}>
      <FieldGroup>
        <div className="flex flex-col items-center gap-1 text-center">
          <h1 className="text-2xl font-bold">Login to your account</h1>
          <p className="text-sm text-balance text-muted-foreground">
            Enter your email below to login to your account
          </p>
        </div>
        <ContainedField
          id="email"
          name="email"
          label="Email"
          required
          type="email"
          placeholder="m@example.com"
          value={email}
          onChange={(event) => onEmailChange(event.target.value)}
        />
        <div className="space-y-1.5">
          <div className="flex justify-end">
            <a
              href={forgotPasswordHref}
              className="ml-auto text-sm underline-offset-4 hover:underline"
            >
              Forgot your password?
            </a>
          </div>
          <ContainedField
            id="password"
            name="password"
            label="Password"
            required
            password
            placeholder="********"
            value={password}
            onChange={(event) => onPasswordChange(event.target.value)}
          />
        </div>
        {error ? <p className="text-destructive text-sm text-center">{error}</p> : null}
        {googleEnabled ? (
          <>
            <div className="flex items-center gap-3 text-xs text-muted-foreground">
              <span className="h-px flex-1 bg-border" />
              or continue with
              <span className="h-px flex-1 bg-border" />
            </div>
            <a href={googleAuthUrl} className={buttonVariants({ variant: "outline", className: "w-full" })}>
              <HugeiconsIcon icon={GoogleIcon} strokeWidth={2} className="size-4" />
              Google
            </a>
          </>
        ) : null}
        <Field>
          <Button type="submit" disabled={busy}>
            {busy ? "Signing in…" : "Login"}
          </Button>
        </Field>
      </FieldGroup>
    </form>
  )
}
