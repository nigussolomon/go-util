import { api } from "../api"

export type AdminUser = {
  id: number
  email: string
  name?: string
  phone?: string
  isActive?: boolean
}

export type UserMeta = {
  page?: number
  limit?: number
  total?: number
  totalPages?: number
}

export type UserListResponse = {
  data?: { data?: AdminUser[]; meta?: UserMeta }
}

export type Role = {
  id: number
  name: string
  description?: string
  permissions?: string[]
  type?: "system" | "user" | "api"
}

export type RoleListResponse = { data?: Role[] }
export type PermissionListResponse = { data?: string[] }

export type AuditRequestInfo = {
  method?: string
  path?: string
  query?: Record<string, string>
  headers?: Record<string, string>
  body?: unknown
}

export type AuditResponseInfo = {
  status?: number
  body?: unknown
}

export type AuditDetails = {
  request?: AuditRequestInfo
  response?: AuditResponseInfo
  before?: unknown
  after?: unknown
}

export type AuditLog = {
  id: string
  action: string
  entity: string
  entityId?: string
  tenantId?: string
  userId?: string
  ip?: string
  userAgent?: string
  requestId?: string
  status?: number
  createdAt: string
  updatedAt?: string
  metadata?: {
    method?: string
    path?: string
    duration?: string
    [key: string]: unknown
  }
  details?: AuditDetails
}

export type AuditLogListResponse = {
  data?: AuditLog[]
  meta?: { page?: number; limit?: number; total?: number; totalPages?: number }
}

export type AuditFilters = {
  entities?: string[]
  actions?: string[]
  statuses?: string[]
}

export type AuditFiltersResponse = { data?: AuditFilters }

export type MetricsPoint = {
  timestamp: string
  total: number
  errorRate: number
  p50Ms: number
  p95Ms: number
  p99Ms: number
}

export type ObservabilityMetrics = {
  windowMinutes: number
  generatedAt: string
  total: number
  status: {
    informational: number
    success: number
    redirect: number
    clientError: number
    serverError: number
  }
  latency: { p50Ms: number; p95Ms: number; p99Ms: number; maxMs: number }
  series: MetricsPoint[]
  routes: Array<{
    route: string
    total: number
    errorRate: number
    p50Ms: number
    p95Ms: number
    p99Ms: number
  }>
}

export type ObservabilityMetricsResponse = { data?: ObservabilityMetrics }

export type LiveRequestEvent = {
  method: string
  route: string
  status: number
  statusClass: string
  durationMs: number
  timestamp: string
}

export type ObservabilityStreamState = "connecting" | "live" | "reconnecting" | "paused"

export type ObservabilityStreamHandlers = {
  onSnapshot?: (snapshot: ObservabilityMetrics) => void
  onRequest?: (event: LiveRequestEvent) => void
  onBackendStatus?: (available: boolean) => void
  onStateChange?: (state: Exclude<ObservabilityStreamState, "paused">) => void
}

/**
 * Opens a Server-Sent Events subscription to /api/observability/stream using
 * the session's httpOnly cookie. Returns an unsubscribe cleanup function.
 */
export function subscribeObservabilityStream(
  window: "15m" | "1h" | "6h" | "24h",
  handlers: ObservabilityStreamHandlers,
): () => void {
  const url = `/api/observability/stream?window=${encodeURIComponent(window)}`
  handlers.onStateChange?.("connecting")
  const source = new EventSource(url, { withCredentials: true })

  source.onopen = () => {
    handlers.onStateChange?.("live")
  }
  source.onerror = () => {
    handlers.onStateChange?.("reconnecting")
  }
  source.addEventListener("snapshot", (msg) => {
    try {
      const parsed = JSON.parse((msg as MessageEvent<string>).data) as ObservabilityMetrics
      handlers.onStateChange?.("live")
      handlers.onBackendStatus?.(true)
      handlers.onSnapshot?.(parsed)
    } catch {
      // Ignore malformed frames.
    }
  })
  source.addEventListener("request", (msg) => {
    try {
      const parsed = JSON.parse((msg as MessageEvent<string>).data) as LiveRequestEvent
      handlers.onStateChange?.("live")
      handlers.onRequest?.(parsed)
    } catch {
      // Ignore malformed frames.
    }
  })
  source.addEventListener("status", (msg) => {
    try {
      const parsed = JSON.parse((msg as MessageEvent<string>).data) as {
        backendAvailable?: boolean
      }
      handlers.onBackendStatus?.(Boolean(parsed.backendAvailable))
    } catch {
      // Ignore malformed frames.
    }
  })

  return () => {
    source.close()
  }
}

export type GetAuditLogsArgs = {
  page?: number
  limit?: number
  entity?: string
  action?: string
  status?: number
}

export type GetUsersArgs = {
  page?: number
  limit?: number
  q?: string
}

export const adminEndpoints = api.injectEndpoints({
  endpoints: (builder) => ({
    getUsers: builder.query<UserListResponse, GetUsersArgs | void>({
      query: (args) => ({ url: "/auth/users", params: args ?? undefined }),
      providesTags: ["User"],
    }),
    getRoles: builder.query<RoleListResponse, { q?: string; type?: string } | void>({
      query: (args) => ({ url: "/auth/roles", params: args ?? undefined }),
      providesTags: ["Role"],
    }),
    getAdminPermissions: builder.query<
      PermissionListResponse,
      { q?: string; resource?: string } | void
    >({
      query: (args) => ({ url: "/auth/permissions", params: args ?? undefined }),
      providesTags: ["Permission"],
    }),
    assignRolePermissions: builder.mutation<
      unknown,
      { roleId: number | string; permissions: string[] }
    >({
      query: ({ roleId, permissions }) => ({
        url: `/auth/roles/${roleId}/permissions`,
        method: "POST",
        body: { permissions },
      }),
      invalidatesTags: ["Role", "Permission", "Auth", "Audit"],
    }),
    removeRolePermission: builder.mutation<
      unknown,
      { roleId: number | string; permission: string }
    >({
      query: ({ roleId, permission }) => ({
        url: `/auth/roles/${roleId}/permissions`,
        method: "DELETE",
        body: { permissions: [permission] },
      }),
      invalidatesTags: ["Role", "Permission", "Auth", "Audit"],
    }),
    getAuditFilters: builder.query<AuditFiltersResponse, void>({
      query: () => "/auditlogs/filters",
      providesTags: ["Audit"],
    }),
    getAuditLogs: builder.query<AuditLogListResponse, GetAuditLogsArgs | void>({
      query: (args) => ({ url: "/auditlogs", params: args ?? undefined }),
      providesTags: ["Audit"],
    }),
    getObservabilityMetrics: builder.query<
      ObservabilityMetricsResponse,
      { window?: "15m" | "1h" | "6h" | "24h" } | void
    >({
      query: (args) => ({ url: "/observability/metrics", params: args ?? undefined }),
      providesTags: ["Audit"],
    }),
    getUserRoles: builder.query<RoleListResponse, number | string>({
      query: (userId) => `/auth/users/${userId}/roles`,
      providesTags: ["User"],
    }),
    assignUserRole: builder.mutation<
      unknown,
      { userId: number | string; roleId: number | string }
    >({
      query: ({ userId, roleId }) => ({
        url: `/auth/users/${userId}/roles/${roleId}`,
        method: "POST",
      }),
      invalidatesTags: ["User", "Auth", "Audit"],
    }),
    removeUserRole: builder.mutation<
      unknown,
      { userId: number | string; roleId: number | string }
    >({
      query: ({ userId, roleId }) => ({
        url: `/auth/users/${userId}/roles/${roleId}`,
        method: "DELETE",
      }),
      invalidatesTags: ["User", "Auth", "Audit"],
    }),
    createUser: builder.mutation<unknown, Record<string, unknown>>({
      query: (body) => ({ url: "/auth/users", method: "POST", body }),
      invalidatesTags: ["User", "Audit"],
    }),
    updateUser: builder.mutation<
      unknown,
      { id: number | string; body: Record<string, unknown> }
    >({
      query: ({ id, body }) => ({
        url: `/auth/users/${id}`,
        method: "PATCH",
        body,
      }),
      invalidatesTags: ["User", "Audit"],
    }),
    createRole: builder.mutation<unknown, { name: string; permissions?: string[]; type?: string; description?: string }>({
      query: (body) => ({ url: "/auth/roles", method: "POST", body }),
      invalidatesTags: ["Role", "Permission", "Audit"],
    }),
    activateUser: builder.mutation<unknown, number | string>({
      query: (id) => ({ url: `/auth/users/${id}/activate`, method: "POST" }),
      invalidatesTags: ["User", "Audit"],
    }),
    deactivateUser: builder.mutation<unknown, number | string>({
      query: (id) => ({ url: `/auth/users/${id}/deactivate`, method: "POST" }),
      invalidatesTags: ["User", "Audit"],
    }),
  }),
})

export const {
  useGetUsersQuery,
  useGetRolesQuery,
  useGetAdminPermissionsQuery,
  useAssignRolePermissionsMutation,
  useRemoveRolePermissionMutation,
  useGetAuditFiltersQuery,
  useGetAuditLogsQuery,
  useGetObservabilityMetricsQuery,
  useGetUserRolesQuery,
  useAssignUserRoleMutation,
  useRemoveUserRoleMutation,
  useCreateUserMutation,
  useUpdateUserMutation,
  useCreateRoleMutation,
  useActivateUserMutation,
  useDeactivateUserMutation,
} = adminEndpoints
