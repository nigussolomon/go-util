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
  permissions?: string[]
}

export type RoleListResponse = { data?: Role[] }
export type PermissionListResponse = { data?: string[] }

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
    getRoles: builder.query<RoleListResponse, { q?: string } | void>({
      query: (args) => ({ url: "/auth/roles", params: args ?? undefined }),
      providesTags: ["Role"],
    }),
    getAdminPermissions: builder.query<PermissionListResponse, { q?: string } | void>({
      query: (args) => ({ url: "/auth/permissions", params: args ?? undefined }),
      providesTags: ["Permission"],
    }),
    activateUser: builder.mutation<unknown, number | string>({
      query: (id) => ({ url: `/auth/users/${id}/activate`, method: "POST" }),
      invalidatesTags: ["User"],
    }),
    deactivateUser: builder.mutation<unknown, number | string>({
      query: (id) => ({ url: `/auth/users/${id}/deactivate`, method: "POST" }),
      invalidatesTags: ["User"],
    }),
  }),
})

export const {
  useGetUsersQuery,
  useGetRolesQuery,
  useGetAdminPermissionsQuery,
  useActivateUserMutation,
  useDeactivateUserMutation,
} = adminEndpoints
