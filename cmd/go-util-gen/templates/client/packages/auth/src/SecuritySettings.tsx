"use client"

import { useState, type FormEvent } from "react"

import {
  useDisableMfaMutation,
  useEnableMfaMutation,
  useGetAuthConfigQuery,
  useGetMfaStatusQuery,
  useGetOAuthConnectionsQuery,
  useGetSecurityQuestionsQuery,
  useRequestOtpMutation,
  useSaveSecurityQuestionsMutation,
  useUnlinkOAuthMutation,
} from "@workspace/api"
import { useAuth } from "./context"
import { HugeiconsIcon } from "@hugeicons/react"
import { GoogleIcon } from "@hugeicons/core-free-icons"
import { Button, buttonVariants } from "@workspace/ui/components/button"
import { ContainedField } from "@workspace/ui/components/contained-field"
import { ContainedSelect } from "@workspace/ui/components/contained-select"
import { Separator } from "@workspace/ui/components/separator"
import { StatusBadge } from "@workspace/ui/components/status-badge"
import { useToast } from "@workspace/ui/components/toaster"

export function SecuritySettings({
  showMfa = true,
  showQuestions = true,
  showSocial = true,
}: {
  showMfa?: boolean
  showQuestions?: boolean
  showSocial?: boolean
}) {
  const toast = useToast()
  const { user } = useAuth()
  const [code, setCode] = useState("")
  const [sent, setSent] = useState(false)
  const [answers, setAnswers] = useState([
    { questionKey: "", answer: "" },
    { questionKey: "", answer: "" },
  ])

  const { data: status, isLoading } = useGetMfaStatusQuery(undefined, {
    skip: !showMfa,
  })
  const { data: catalog } = useGetSecurityQuestionsQuery(undefined, {
    skip: !showQuestions,
  })
  const [requestOtp, { isLoading: sending }] = useRequestOtpMutation()
  const [enableMfa, { isLoading: enabling }] = useEnableMfaMutation()
  const [disableMfa, { isLoading: disabling }] = useDisableMfaMutation()
  const [saveAnswers, { isLoading: saving }] = useSaveSecurityQuestionsMutation()
  const { data: authConfig } = useGetAuthConfigQuery()
  const { data: connections } = useGetOAuthConnectionsQuery(undefined, {
    skip: !showSocial,
  })
  const [unlink, { isLoading: unlinking }] = useUnlinkOAuthMutation()

  const enabled = status?.data?.enabled ?? false
  const configured = status?.data?.questions ?? []
  const questions = catalog?.data ?? []
  const otpChannel = authConfig?.data?.otpChannel ?? "email"
  const isSmsChannel = otpChannel === "phone" || otpChannel === "sms"
  const otpIdentifier = isSmsChannel
    ? (user?.phone ?? user?.email ?? "")
    : (user?.email ?? user?.phone ?? "")
  const otpDestinationLabel = isSmsChannel ? "your phone" : "your email"

  async function sendCode() {
    if (!otpIdentifier) {
      toast.error("No contact method available for verification codes")
      return
    }
    try {
      await requestOtp({ identifier: otpIdentifier }).unwrap()
      setSent(true)
      toast.success("Code sent", `Check ${otpDestinationLabel} for the verification code.`)
    } catch {
      toast.error("Could not send code")
    }
  }

  async function toggle(event: FormEvent) {
    event.preventDefault()
    try {
      if (enabled) await disableMfa({ otpCode: code }).unwrap()
      else await enableMfa({ otpCode: code }).unwrap()
      toast.success(enabled ? "MFA disabled" : "MFA enabled")
      setCode("")
      setSent(false)
    } catch {
      toast.error(enabled ? "Could not disable MFA" : "Could not enable MFA")
    }
  }

  async function save(event: FormEvent) {
    event.preventDefault()
    try {
      await saveAnswers({ answers }).unwrap()
      toast.success("Recovery questions saved")
    } catch {
      toast.error("Choose two different questions and provide answers")
    }
  }

  return (
    <>
      {showMfa ? (
      <div className="space-y-4">
        <div className="space-y-1">
          <h2 className="text-base font-semibold">Two-factor authentication</h2>
          <p className="text-sm text-muted-foreground">
            Add a one-time verification code step after your password.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <StatusBadge label={enabled ? "Enabled" : "Disabled"} tone={enabled ? "success" : "neutral"} />
          {isLoading ? <span className="text-sm text-muted-foreground">Loading…</span> : null}
        </div>
        <form onSubmit={toggle} className="grid gap-3 md:grid-cols-2">
          <ContainedField
            label="Verification code"
            value={code}
            onChange={(event) => setCode(event.target.value)}
            placeholder="6-digit code"
            inputMode="numeric"
          />
          <div className="flex flex-wrap items-end gap-2 md:justify-end">
            <Button type="button" variant="outline" onClick={sendCode} disabled={sending}>
              {sending ? "Sending…" : "Send code"}
            </Button>
            <Button type="submit" disabled={!code || enabling || disabling}>
              {enabling || disabling ? "Saving…" : enabled ? "Disable MFA" : "Enable MFA"}
            </Button>
          </div>
        </form>
        {!sent && !enabled ? (
          <p className="text-xs text-muted-foreground">Send a code before enabling MFA.</p>
        ) : null}
      </div>
      ) : null}

      {showMfa && showQuestions ? <Separator /> : null}

      {showQuestions ? (
      <div className="space-y-4">
        <div className="space-y-1">
          <h2 className="text-base font-semibold">Security questions</h2>
          <p className="text-sm text-muted-foreground">
            Use these to recover access if you lose your second factor. Answers are hashed.
          </p>
        </div>
        {configured.length > 0 ? (
          <p className="text-sm text-muted-foreground">
            Configured: {configured.join(", ")}
          </p>
        ) : null}
        <form onSubmit={save} className="space-y-3">
          {answers.map((item, index) => (
            <div key={index} className="grid gap-3 md:grid-cols-2">
              <ContainedSelect
                label={`Question ${index + 1}`}
                value={item.questionKey}
                onValueChange={(value) =>
                  setAnswers((current) =>
                    current.map((entry, i) => (i === index ? { ...entry, questionKey: value } : entry)),
                  )
                }
                placeholder="Choose a question"
                options={questions.map((question) => ({
                  value: question.key,
                  label: question.prompt,
                }))}
              />
              <ContainedField
                label="Answer"
                value={item.answer}
                onChange={(event) =>
                  setAnswers((current) =>
                    current.map((entry, i) => (i === index ? { ...entry, answer: event.target.value } : entry)),
                  )
                }
                placeholder="Your answer"
              />
            </div>
          ))}
          <div className="flex justify-end">
            <Button type="submit" disabled={saving}>
              {saving ? "Saving…" : "Save questions"}
            </Button>
          </div>
        </form>
      </div>
      ) : null}

      {(showMfa || showQuestions) && showSocial && authConfig?.data?.googleEnabled ? <Separator /> : null}

      {showSocial && authConfig?.data?.googleEnabled ? (
        <div className="space-y-4">
          <div className="space-y-1">
            <h2 className="text-base font-semibold">Connected accounts</h2>
            <p className="text-sm text-muted-foreground">
              Sign in with a linked provider.
            </p>
          </div>
          <div className="space-y-3">
            {(connections?.data ?? []).map((connection) => (
              <div
                key={connection.provider}
                className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border bg-background p-4"
              >
                <div className="flex items-center gap-3">
                  <span className="flex size-9 items-center justify-center rounded-lg border">
                    <HugeiconsIcon icon={GoogleIcon} strokeWidth={2} className="size-4" />
                  </span>
                  <div className="leading-tight">
                    <p className="font-medium capitalize">{connection.provider}</p>
                    <p className="text-xs text-muted-foreground">{connection.email}</p>
                  </div>
                </div>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={unlinking}
                  onClick={() =>
                    void unlink(connection.provider)
                      .unwrap()
                      .then(() => toast.success("Account disconnected"))
                      .catch(() => toast.error("Could not disconnect"))
                  }
                >
                  Disconnect
                </Button>
              </div>
            ))}
            {!(connections?.data ?? []).some((item) => item.provider === "google") ? (
              <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border bg-background p-4">
                <div className="flex items-center gap-3">
                  <span className="flex size-9 items-center justify-center rounded-lg border">
                    <HugeiconsIcon icon={GoogleIcon} strokeWidth={2} className="size-4" />
                  </span>
                  <div className="leading-tight">
                    <p className="font-medium">Google</p>
                    <p className="text-xs text-muted-foreground">Not connected</p>
                  </div>
                </div>
                <a href="/api/auth/oauth/google" className={buttonVariants({ variant: "outline", size: "sm" })}>
                  Connect
                </a>
              </div>
            ) : null}
          </div>
        </div>
      ) : null}
    </>
  )
}
