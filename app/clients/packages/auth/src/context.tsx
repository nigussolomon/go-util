import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react"
import {
  api,
  useAppDispatch,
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
export type AuthUser = { id?: string; email?: string; name?: string; phone?: string }

type AuthContextValue = {
  status: AuthStatus
  user: AuthUser | null
  permissions: string[]
  login: (email: string, password: string) => Promise<void>
  logout: () => Promise<void>
  clearSession: () => void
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

export function AuthProvider({
  children,
  impersonationEnabled = true,
}: {
  children: ReactNode
  impersonationEnabled?: boolean
}) {
  const dispatch = useAppDispatch()
  const [status, setStatus] = useState<AuthStatus>("checking")
  const statusRef = useRef<AuthStatus>("checking")
  statusRef.current = status
  const [mfaRequired, setMfaRequired] = useState(false)
  const [mfaIdentifier, setMfaIdentifier] = useState("")
  const [loginRequest] = useLoginMutation()
  const [loginWithOtp] = useLoginWithOtpMutation()
  const [startRequest] = useStartImpersonationMutation()
  const [stopRequest] = useStopImpersonationMutation()
  const [logoutRequest] = useLogoutMutation()
  const {
    data: me,
    isLoading: meLoading,
    isFetching: meFetching,
    isError: meError,
    refetch,
  } = useGetMeQuery(undefined, {
    skip: status === "out",
    refetchOnFocus: status === "in",
    refetchOnReconnect: status === "in",
  })
  const { data: perms, refetch: refetchPerms } = useGetPermissionsQuery(undefined, {
    skip: status !== "in",
    refetchOnFocus: true,
    refetchOnReconnect: true,
  })
  const { data: impersonationData, refetch: refetchImpersonation } =
    useGetImpersonationStatusQuery(undefined, {
      skip: status !== "in" || !impersonationEnabled,
    })
  const impersonation =
    impersonationEnabled && impersonationData?.data?.active
      ? impersonationData.data
      : null

  useEffect(() => {
    if (meLoading || meFetching) return
    if (meError || !me?.data) {
      setStatus("out")
      return
    }
    setStatus("in")
  }, [me, meLoading, meFetching, meError])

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
      if (impersonationEnabled) await refetchImpersonation()
      return result.data?.url ?? "/"
    },
    [startRequest, impersonationEnabled, refetchImpersonation],
  )

  const stopImpersonation = useCallback(async () => {
    const result = await stopRequest().unwrap()
    setStatus("checking")
    if (impersonationEnabled) await refetchImpersonation()
    return result.data?.url ?? "/"
  }, [stopRequest, impersonationEnabled, refetchImpersonation])

  const clearSession = useCallback(() => {
    markSessionInvalid()
    dispatch(api.util.resetApiState())
    setStatus("out")
  }, [dispatch])

  const logout = useCallback(async () => {
    await logoutRequest().unwrap().catch(() => undefined)
    clearSession()
  }, [logoutRequest, clearSession])

  // Re-check the cookie session; used on navigation and after auth failures.
  const validateSession = useCallback(async () => {
    try {
      const result = await refetch()
      if (result.data?.data) {
        setStatus("in")
        void refetchPerms()
        return true
      }
      setStatus("out")
      return false
    } catch {
      // The initial /auth/me fetch may not have started yet (StrictMode effect
      // ordering); let that fetch settle the status instead.
      return true
    }
  }, [refetch, refetchPerms])

  useEffect(() => {
    setAuthFailureHandler(() => {
      markSessionInvalid()
      const wasSignedIn = statusRef.current === "in"
      setStatus("out")
      if (wasSignedIn) {
        dispatch(api.util.resetApiState())
      }
    })
    return () => setAuthFailureHandler(null)
  }, [dispatch])

  const permissions = useMemo(() => extractPermissions(perms), [perms])
  const hasPermission = useCallback(
    (permission: string) => {
      if (status !== "in") return false
      if (permissions.includes(permission)) return true
      // Strict least-privilege: admin.impersonate is never implicitly granted
      // by admin.access (matches go-auth backend enforcement).
      if (permission === "admin.impersonate") return false
      return permissions.includes("admin.access")
    },
    [permissions, status],
  )

  const value = useMemo(
    () => ({
      status, user: me?.data ?? null, permissions, login, logout, clearSession, validateSession,
      hasPermission, mfaRequired, mfaIdentifier, completeMfa, cancelMfa,
      impersonating: !!impersonation, impersonation,
      startImpersonation, stopImpersonation,
    }),
    [status, me, permissions, login, logout, clearSession, validateSession, hasPermission,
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
