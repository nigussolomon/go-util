"use client"

import { useState, type FormEvent } from "react"

import {
  useDisableMfaMutation,
  useEnableMfaMutation,
  useGetMfaStatusQuery,
  useGetSecurityQuestionsQuery,
  useRequestOtpMutation,
  useSaveSecurityQuestionsMutation,
} from "@workspace/api"
import { useAuth } from "@workspace/auth"
import { Button } from "@workspace/ui/components/button"
import { ContainedField } from "@workspace/ui/components/contained-field"
import { ContainedSelect } from "@workspace/ui/components/contained-select"
import { StatusBadge } from "@workspace/ui/components/status-badge"
import { useToast } from "@workspace/ui/components/toaster"

export function SecuritySettings({
  showMfa = true,
  showQuestions = true,
}: {
  showMfa?: boolean
  showQuestions?: boolean
}) {
  const toast = useToast()
  const { user } = useAuth()
  const [code, setCode] = useState("")
  const [sent, setSent] = useState(false)
  const [answers, setAnswers] = useState([
    { questionKey: "", answer: "" },
    { questionKey: "", answer: "" },
  ])

  const { data: status, isLoading } = useGetMfaStatusQuery()
  const { data: catalog } = useGetSecurityQuestionsQuery()
  const [requestOtp, { isLoading: sending }] = useRequestOtpMutation()
  const [enableMfa, { isLoading: enabling }] = useEnableMfaMutation()
  const [disableMfa, { isLoading: disabling }] = useDisableMfaMutation()
  const [saveAnswers, { isLoading: saving }] = useSaveSecurityQuestionsMutation()

  const enabled = status?.data?.enabled ?? false
  const configured = status?.data?.questions ?? []
  const questions = catalog?.data ?? []

  async function sendCode() {
    try {
      await requestOtp({ identifier: user?.email ?? "" }).unwrap()
      setSent(true)
      toast.success("Code sent", "Check your email for the verification code.")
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
      <section className="space-y-4 rounded-lg border border-border p-5">
        <div className="space-y-1">
          <h2 className="text-base font-semibold">Two-factor authentication</h2>
          <p className="text-sm text-muted-foreground">
            Add an email code step after your password.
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
      </section>
      ) : null}

      {showQuestions ? (
      <section className="space-y-4 rounded-lg border border-border p-5">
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
      </section>
      ) : null}
    </>
  )
}
