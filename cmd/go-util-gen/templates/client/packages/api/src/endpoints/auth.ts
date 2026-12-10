import { api } from "../api"
import { clearTokens, extractTokens } from "../tokens"

export type LoginRequest = { email: string; password: string }
export type MeResponse = { data?: { id?: string; email?: string; name?: string } }
export type PermissionsResponse = { data?: string[] }

export const authEndpoints = api.injectEndpoints({
  endpoints: (builder) => ({
    login: builder.mutation<unknown, LoginRequest>({
      query: (body) => ({ url: "/auth/login", method: "POST", body }),
      transformResponse: (response: unknown) => {
        extractTokens(response)
        return response
      },
      invalidatesTags: ["Auth", "User"],
    }),
    logout: builder.mutation<unknown, void>({
      query: () => ({ url: "/auth/logout", method: "POST" }),
      transformResponse: (response: unknown) => {
        clearTokens()
        return response
      },
      invalidatesTags: ["Auth", "User"],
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

export const { useLoginMutation, useLogoutMutation, useGetMeQuery, useGetPermissionsQuery } = authEndpoints
