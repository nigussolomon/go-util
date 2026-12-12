import { api } from "../api"

export type ImpersonationStatus = {
  data?: {
    active: boolean
    actorId: string
    targetId: string
    portal: string
    expiresAt: string
  }
}

export type StartImpersonationResponse = {
  data?: { status?: ImpersonationStatus["data"]; url?: string }
}

export const impersonationEndpoints = api.injectEndpoints({
  endpoints: (builder) => ({
    getImpersonationStatus: builder.query<ImpersonationStatus, void>({
      query: () => "/auth/impersonate/status",
      providesTags: ["User"],
    }),
    startImpersonation: builder.mutation<
      StartImpersonationResponse,
      { userId: string | number; portal: string }
    >({
      query: ({ userId, portal }) => ({
        url: `/auth/impersonate/${userId}`,
        method: "POST",
        body: { portal },
      }),
      invalidatesTags: ["Auth", "User", "Audit"],
    }),
    stopImpersonation: builder.mutation<{ data?: { url?: string } }, void>({
      query: () => ({ url: "/auth/impersonate/stop", method: "POST" }),
      invalidatesTags: ["Auth", "User", "Audit"],
    }),
  }),
})

export const {
  useGetImpersonationStatusQuery,
  useStartImpersonationMutation,
  useStopImpersonationMutation,
} = impersonationEndpoints
