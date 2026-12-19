import { api } from "../api"
import type { AdminUser } from "./admin"

export type ProfileUpdate = {
  name?: string
  email?: string
  phone?: string
}

export type PasswordUpdate = {
  currentPassword: string
  newPassword: string
}

export type UserSession = {
  id: string
  userId: string
  createdAt: string
  expiresAt: string
  lastUsedAt?: string
  revokedAt?: string
}

export type SessionListResponse = { data?: UserSession[] }
export type UserResponse = { data?: AdminUser }
export type HealthResponse = {
  status: string
  features?: {
    pipes?: boolean
    bots?: boolean
  }
}

export const settingsEndpoints = api.injectEndpoints({
  endpoints: (builder) => ({
    getHealth: builder.query<HealthResponse, void>({
      query: () => "/health",
    }),
    getUser: builder.query<UserResponse, number | string>({
      query: (id) => `/auth/users/${id}`,
      providesTags: ["User"],
    }),
    deleteUser: builder.mutation<unknown, number | string>({
      query: (id) => ({ url: `/auth/users/${id}`, method: "DELETE" }),
      invalidatesTags: ["User", "Audit"],
    }),
    updateProfile: builder.mutation<unknown, ProfileUpdate>({
      query: (body) => ({ url: "/auth/me", method: "PATCH", body }),
      invalidatesTags: ["User", "Audit"],
    }),
    updatePassword: builder.mutation<unknown, PasswordUpdate>({
      query: (body) => ({ url: "/auth/update-password", method: "POST", body }),
      invalidatesTags: ["Audit"],
    }),
    logoutAll: builder.mutation<unknown, void>({
      query: () => ({ url: "/auth/logout-all", method: "POST" }),
      invalidatesTags: ["Auth", "User", "Audit"],
    }),
    listSessions: builder.query<SessionListResponse, number | string>({
      query: (userId) => `/auth/users/${userId}/sessions`,
      providesTags: ["User"],
    }),
    revokeSession: builder.mutation<
      unknown,
      { userId: number | string; sessionId: string }
    >({
      query: ({ userId, sessionId }) => ({
        url: `/auth/users/${userId}/sessions/${sessionId}`,
        method: "DELETE",
      }),
      invalidatesTags: ["User", "Audit"],
    }),
  }),
})

export const {
  useGetHealthQuery,
  useGetUserQuery,
  useDeleteUserMutation,
  useUpdateProfileMutation,
  useUpdatePasswordMutation,
  useLogoutAllMutation,
  useListSessionsQuery,
  useRevokeSessionMutation,
} = settingsEndpoints
