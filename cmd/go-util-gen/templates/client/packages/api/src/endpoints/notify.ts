import { api } from "../api"

export type NotificationItem = {
  id: string | number
  title?: string
  body?: string
  channel?: string
  status?: string
  createdAt?: string
}

export type NotificationListResponse = {
  data?: NotificationItem[]
  message?: string
  status?: string
}

export const notifyEndpoints = api.injectEndpoints({
  endpoints: (builder) => ({
    getMyNotifications: builder.query<NotificationListResponse, void>({
      query: () => "/notify/mine",
      providesTags: ["Notification"],
    }),
    registerDevice: builder.mutation<unknown, { token: string; platform?: string }>({
      query: (body) => ({ url: "/notify/devices", method: "POST", body }),
      invalidatesTags: ["Notification"],
    }),
    unregisterDevice: builder.mutation<unknown, { token: string }>({
      query: (body) => ({ url: "/notify/devices", method: "DELETE", body }),
      invalidatesTags: ["Notification"],
    }),
  }),
})

export const {
  useGetMyNotificationsQuery,
  useRegisterDeviceMutation,
  useUnregisterDeviceMutation,
} = notifyEndpoints
