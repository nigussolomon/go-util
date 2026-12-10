import {
  createApi,
  fetchBaseQuery,
  type BaseQueryFn,
  type FetchArgs,
  type FetchBaseQueryError,
} from "@reduxjs/toolkit/query/react"

const rawBaseQuery = fetchBaseQuery({
  baseUrl: "/api",
  credentials: "include",
})

let refreshPromise: Promise<boolean> | null = null
let authFailureHandler: (() => void) | null = null

/** Registered by AuthProvider so a failed refresh can end the session in UI. */
export function setAuthFailureHandler(handler: (() => void) | null) {
  authFailureHandler = handler
}

function refreshSession() {
  if (!refreshPromise) {
    refreshPromise = (async () => {
      try {
        const response = await fetch("/api/auth/refresh", {
          method: "POST",
          credentials: "include",
          headers: { "Content-Type": "application/json" },
          body: "{}",
        })
        return response.ok
      } catch {
        return false
      }
    })().finally(() => {
      refreshPromise = null
    })
  }
  return refreshPromise
}

export const baseQueryWithReauth: BaseQueryFn<string | FetchArgs, unknown, FetchBaseQueryError> = async (
  args,
  api,
  extraOptions,
) => {
  let result = await rawBaseQuery(args, api, extraOptions)
  if (result.error?.status === 401) {
    if (await refreshSession()) {
      result = await rawBaseQuery(args, api, extraOptions)
    } else {
      authFailureHandler?.()
    }
  }
  return result
}

export const api = createApi({
  reducerPath: "api",
  baseQuery: baseQueryWithReauth,
  tagTypes: ["Auth", "User", "Role", "Permission", "Post", "File", "Pipe", "Project", "Audit"],
  endpoints: () => ({}),
})
