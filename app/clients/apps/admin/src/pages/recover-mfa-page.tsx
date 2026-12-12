"use client"

import { useState, type FormEvent } from "react"

import {
  useGetSecurityQuestionsQuery,
  useRecoverMfaMutation,
} from "@workspace/api"
import { Button } from "@workspace/ui/components/button"
import { ContainedField } from "@workspace/ui/components/contained-field"
import { ContainedSelect } from "@workspace/ui/components/contained-select"
import { useToast } from "@workspace/ui/components/toaster"

import { useAppRoute } from "@/router"

export function RecoverMfaPage() {
  const toast = useToast()
  const { navigate } = useAppRoute()
  const [email, setEmail] = useState("")
  const [questionKey, setQuestionKey] = useState("")
  const [answer, setAnswer] = useState("")
  const { data: catalog } = useGetSecurityQuestionsQuery()
  const [recover, { isLoading }] = useRecoverMfaMutation()

  async function submit(event: FormEvent) {
    event.preventDefault()
    try {
      await recover({ email, questionKey, answer }).unwrap()
      toast.success("MFA disabled", "Sign in again with your password.")
      navigate("/")
    } catch {
      toast.error("Could not verify that answer")
    }
  }

  return (
    <div className="flex min-h-svh items-center justify-center p-6">
      <form onSubmit={submit} className="w-full max-w-sm space-y-5">
        <div className="space-y-1 text-center">
          <h1 className="text-2xl font-bold">Recover your account</h1>
          <p className="text-sm text-muted-foreground">
            Answer a security question to turn off two-factor authentication.
          </p>
        </div>
        <ContainedField
          label="Email"
          type="email"
          required
          value={email}
          onChange={(event) => setEmail(event.target.value)}
          placeholder="name@example.com"
        />
        <ContainedSelect
          label="Security question"
          value={questionKey}
          onValueChange={setQuestionKey}
          placeholder="Choose a question"
          options={(catalog?.data ?? []).map((question) => ({
            value: question.key,
            label: question.prompt,
          }))}
        />
        <ContainedField
          label="Answer"
          required
          value={answer}
          onChange={(event) => setAnswer(event.target.value)}
          placeholder="Your answer"
        />
        <Button type="submit" className="w-full" disabled={isLoading || !email || !questionKey || !answer}>
          {isLoading ? "Verifying…" : "Recover account"}
        </Button>
        <Button type="button" variant="ghost" className="w-full" onClick={() => navigate("/")}>
          Back to login
        </Button>
      </form>
    </div>
  )
}
