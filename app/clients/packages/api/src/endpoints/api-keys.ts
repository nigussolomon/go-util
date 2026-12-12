import { api } from "../api"

export type ApiKey = {
  id: number
  name: string
  prefix: string
  userId: string
  expiresAt?: string
  allowedHosts?: string[]
  createdAt: string
}

export type ApiKeyWithRaw = ApiKey & { key: string }

export type ApiKeyListResponse = { data?: ApiKey[] }
export type ApiKeyCreateResponse = { data?: ApiKeyWithRaw }

export type CreateApiKeyInput = {
  name: string
  roleIds?: number[]
  expiresAt?: string
  allowedHosts?: string[]
}

export const apiKeyEndpoints = api.injectEndpoints({
  endpoints: (builder) => ({
    listApiKeys: builder.query<ApiKeyListResponse, void>({
      query: () => "/auth/api-keys",
      providesTags: ["User"],
    }),
    createApiKey: builder.mutation<ApiKeyCreateResponse, CreateApiKeyInput>({
      query: (body) => ({ url: "/auth/api-keys", method: "POST", body }),
      invalidatesTags: ["User", "Audit"],
    }),
    rotateApiKey: builder.mutation<ApiKeyCreateResponse, number | string>({
      query: (id) => ({ url: `/auth/api-keys/${id}/rotate`, method: "POST" }),
      invalidatesTags: ["User", "Audit"],
    }),
    revokeApiKey: builder.mutation<unknown, number | string>({
      query: (id) => ({ url: `/auth/api-keys/${id}`, method: "DELETE" }),
      invalidatesTags: ["User", "Audit"],
    }),
    assignApiKeyRole: builder.mutation<
      unknown,
      { keyId: number | string; roleId: number | string }
    >({
      query: ({ keyId, roleId }) => ({
        url: `/auth/api-keys/${keyId}/roles/${roleId}`,
        method: "POST",
      }),
      invalidatesTags: ["User", "Audit"],
    }),
    removeApiKeyRole: builder.mutation<
      unknown,
      { keyId: number | string; roleId: number | string }
    >({
      query: ({ keyId, roleId }) => ({
        url: `/auth/api-keys/${keyId}/roles/${roleId}`,
        method: "DELETE",
      }),
      invalidatesTags: ["User", "Audit"],
    }),
  }),
})

export const {
  useListApiKeysQuery,
  useCreateApiKeyMutation,
  useRotateApiKeyMutation,
  useRevokeApiKeyMutation,
  useAssignApiKeyRoleMutation,
  useRemoveApiKeyRoleMutation,
} = apiKeyEndpoints
