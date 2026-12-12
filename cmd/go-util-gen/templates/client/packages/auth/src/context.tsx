import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from "react"
import {
  useGetMeQuery,
  useGetPermissionsQuery,
  useGetImpersonationStatusQuery,
  useLoginMutation,
  useLoginWithOtpMutation,
  useLogoutMutation,
  useStartImpersonationMutation,
  useStopImpersonationMutation,
  setAuthFailureHandler,
  markSessionValid,
  markSessionInvalid,
} from "@workspace/api"

export type AuthStatus = "checking" | "in" | "out"
export type AuthUser = { id?: string; email?: string; name?: string }

type AuthContextValue = {
  status: AuthStatus
  user: AuthUser | null
  permissions: string[]
  login: (email: string, password: string) => Promise<void>
  logout: () => Promise<void>
  validateSession: () => Promise<boolean>
  hasPermission: (permission: string) => boolean
  mfaRequired: boolean
  mfaIdentifier: string
  completeMfa: (email: string, code: string) => Promise<void>
  cancelMfa: () => void
  impersonating: boolean
  impersonation: { actorId?: string; targetId?: string; portal?: string; expiresAt?: string } | null
  startImpersonation: (userId: string | number, portal: string) => Promise<string>
  stopImpersonation: () => Promise<string>
}

const AuthContext = createContext<AuthContextValue | null>(null)

function extractPermissions(payload: unknown): string[] {
  const body = payload as { data?: string[] | { permissions?: string[] } } | null
  if (Array.isArray(body?.data)) return body.data
  if (Array.isArray(body?.data?.permissions)) return body.data.permissions
  return []
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const [status, setStatus] = useState<AuthStatus>("checking")
  const [mfaRequired, setMfaRequired] = useState(false)
  const [mfaIdentifier, setMfaIdentifier] = useState("")
  const [loginRequest] = useLoginMutation()
  const [loginWithOtp] = useLoginWithOtpMutation()
  const [startRequest] = useStartImpersonationMutation()
  const [stopRequest] = useStopImpersonationMutation()
  const [logoutRequest] = useLogoutMutation()
  const { data: me, isLoading: meLoading, isError: meError, refetch } = useGetMeQuery()
  const { data: perms } = useGetPermissionsQuery(undefined, {
    skip: status !== "in",
  })
  const { data: impersonationData, refetch: refetchImpersonation } =
    useGetImpersonationStatusQuery(undefined, { skip: status !== "in" })
  const impersonation = impersonationData?.data?.active
    ? impersonationData.data
    : null

  useEffect(() => {
    if (meLoading) return
    if (meError || !me?.data) {
      setStatus("out")
      return
    }
    setStatus("in")
  }, [me, meLoading, meError])

  const login = useCallback(
    async (email: string, password: string) => {
      const result = (await loginRequest({ email, password }).unwrap()) as {
        mfaRequired?: boolean
        data?: { mfaRequired?: boolean }
      }
      if (result?.data?.mfaRequired ?? result?.mfaRequired) {
        setMfaIdentifier(email)
        setMfaRequired(true)
        return
      }
      markSessionValid()
      setMfaRequired(false)
      setStatus("checking")
    },
    [loginRequest],
  )

  const completeMfa = useCallback(
    async (email: string, code: string) => {
      await loginWithOtp({ identifier: email, otpCode: code }).unwrap()
      markSessionValid()
      setMfaRequired(false)
      setMfaIdentifier("")
      setStatus("checking")
    },
    [loginWithOtp],
  )

  const cancelMfa = useCallback(() => {
    setMfaRequired(false)
    setMfaIdentifier("")
  }, [])

  const startImpersonation = useCallback(
    async (userId: string | number, portal: string) => {
      const result = await startRequest({ userId, portal }).unwrap()
      setStatus("checking")
      await refetchImpersonation()
      return result.data?.url ?? "/"
    },
    [startRequest, refetchImpersonation],
  )

  const stopImpersonation = useCallback(async () => {
    const result = await stopRequest().unwrap()
    setStatus("checking")
    await refetchImpersonation()
    return result.data?.url ?? "/"
  }, [stopRequest, refetchImpersonation])

  const logout = useCallback(async () => {
    await logoutRequest().unwrap().catch(() => undefined)
    markSessionInvalid()
    setStatus("out")
  }, [logoutRequest])

  // Re-check the cookie session; used on navigation and after auth failures.
  const validateSession = useCallback(async () => {
    try {
      const result = await refetch()
      if (result.data?.data) {
        setStatus("in")
        return true
      }
      setStatus("out")
      return false
    } catch {
      // The initial /auth/me fetch may not have started yet (StrictMode effect
      // ordering); let that fetch settle the status instead.
      return true
    }
  }, [refetch])

  useEffect(() => {
    setAuthFailureHandler(() => {
      markSessionInvalid()
      setStatus("out")
    })
    return () => setAuthFailureHandler(null)
  }, [])

  const permissions = useMemo(() => extractPermissions(perms), [perms])
  const hasPermission = useCallback(
    (permission: string) => status === "in" && (permissions.includes(permission) || permissions.includes("admin.access")),
    [permissions, status],
  )

  const value = useMemo(
    () => ({
      status, user: me?.data ?? null, permissions, login, logout, validateSession,
      hasPermission, mfaRequired, mfaIdentifier, completeMfa, cancelMfa,
      impersonating: !!impersonation, impersonation,
      startImpersonation, stopImpersonation,
    }),
    [status, me, permissions, login, logout, validateSession, hasPermission,
      mfaRequired, mfaIdentifier, completeMfa, cancelMfa, impersonation,
      startImpersonation, stopImpersonation],
  )

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}

export function useAuth() {
  const value = useContext(AuthContext)
  if (!value) throw new Error("useAuth must be used inside AuthProvider")
  return value
}

export function usePermission(permission: string) {
  return useAuth().hasPermission(permission)
}
