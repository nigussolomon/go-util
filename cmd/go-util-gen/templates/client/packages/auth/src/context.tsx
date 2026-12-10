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
  clearTokens,
  hasAccessToken,
  useGetMeQuery,
  useGetPermissionsQuery,
  useLoginMutation,
  useLogoutMutation,
} from "@workspace/api"

export type AuthStatus = "checking" | "in" | "out"
export type AuthUser = { id?: string; email?: string; name?: string }

type AuthContextValue = {
  status: AuthStatus
  user: AuthUser | null
  permissions: string[]
  login: (email: string, password: string) => Promise<void>
  logout: () => Promise<void>
  hasPermission: (permission: string) => boolean
}

const AuthContext = createContext<AuthContextValue | null>(null)

function extractPermissions(payload: unknown): string[] {
  const body = payload as { data?: string[] | { permissions?: string[] } } | null
  if (Array.isArray(body?.data)) return body.data
  if (Array.isArray(body?.data?.permissions)) return body.data.permissions
  return []
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const [status, setStatus] = useState<AuthStatus>(hasAccessToken() ? "checking" : "out")
  const [loginRequest] = useLoginMutation()
  const [logoutRequest] = useLogoutMutation()
  const skip = status === "out"
  const { data: me, isLoading: meLoading, isError: meError } = useGetMeQuery(undefined, { skip })
  const { data: perms } = useGetPermissionsQuery(undefined, { skip })

  useEffect(() => {
    if (status === "out") return
    if (meLoading) return
    if (meError || !me?.data) {
      clearTokens()
      setStatus("out")
      return
    }
    setStatus("in")
  }, [me, meLoading, meError, status])

  const login = useCallback(
    async (email: string, password: string) => {
      await loginRequest({ email, password }).unwrap()
      setStatus("checking")
    },
    [loginRequest],
  )

  const logout = useCallback(async () => {
    await logoutRequest().unwrap().catch(() => undefined)
    clearTokens()
    setStatus("out")
  }, [logoutRequest])

  const permissions = useMemo(() => extractPermissions(perms), [perms])
  const hasPermission = useCallback(
    (permission: string) => status === "in" && (permissions.includes(permission) || permissions.includes("admin.access")),
    [permissions, status],
  )

  const value = useMemo(
    () => ({ status, user: me?.data ?? null, permissions, login, logout, hasPermission }),
    [status, me, permissions, login, logout, hasPermission],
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
