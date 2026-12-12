import { api } from "../api"
export type LoginRequest = { email: string; password: string }
export type MeResponse = { data?: { id?: string; email?: string; name?: string } }
export type PermissionsResponse = { data?: string[] }
export type PasswordResetRequest = { email: string }
export type PasswordResetConfirm = { token: string; newPassword: string }

export const authEndpoints = api.injectEndpoints({
  endpoints: (builder) => ({
    login: builder.mutation<unknown, LoginRequest>({
      query: (body) => ({ url: "/auth/login", method: "POST", body }),
      invalidatesTags: ["Auth", "User", "Audit"],
    }),
    logout: builder.mutation<unknown, void>({
      query: () => ({ url: "/auth/logout", method: "POST" }),
      invalidatesTags: ["Auth", "User", "Audit"],
    }),
    requestPasswordReset: builder.mutation<unknown, PasswordResetRequest>({
      query: (body) => ({ url: "/auth/password-reset/request", method: "POST", body }),
    }),
    resetPassword: builder.mutation<unknown, PasswordResetConfirm>({
      query: (body) => ({ url: "/auth/password-reset/reset", method: "POST", body }),
      invalidatesTags: ["Auth", "User", "Audit"],
    }),
    getMe: builder.query<MeResponse, void>({
      query: () => "/auth/me",
      providesTags: ["User"],
    }),
    getPermissions: builder.query<PermissionsResponse, void>({
      query: () => "/auth/me/permissions",
      providesTags: ["User"],
    }),
  }),
})

export const {
  useLoginMutation,
  useLogoutMutation,
  useGetMeQuery,
  useGetPermissionsQuery,
  useRequestPasswordResetMutation,
  useResetPasswordMutation,
} = authEndpoints
