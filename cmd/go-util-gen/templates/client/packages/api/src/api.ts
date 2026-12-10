import {
  createApi,
  fetchBaseQuery,
  type BaseQueryFn,
  type FetchArgs,
  type FetchBaseQueryError,
} from "@reduxjs/toolkit/query/react"
import { clearTokens, extractTokens, getAccessToken, getRefreshToken, setTokens, type Tokens } from "./tokens"

const rawBaseQuery = fetchBaseQuery({
  baseUrl: "/api",
  credentials: "same-origin",
  prepareHeaders: (headers) => {
    const token = getAccessToken()
    if (token) headers.set("authorization", `Bearer ${token}`)
    return headers
  },
})

let refreshPromise: Promise<Tokens | null> | null = null

function refreshTokens() {
  if (!refreshPromise) {
    refreshPromise = (async () => {
      const refresh = getRefreshToken()
      if (!refresh) {
        clearTokens()
        return null
      }
      try {
        const response = await fetch("/api/auth/refresh", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ refreshToken: refresh }),
        })
        if (!response.ok) {
          clearTokens()
          return null
        }
        return extractTokens(await response.json())
      } catch {
        clearTokens()
        return null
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
    const tokens = await refreshTokens()
    if (tokens) {
      setTokens(tokens)
      result = await rawBaseQuery(args, api, extraOptions)
    }
  }
  return result
}

export const api = createApi({
  reducerPath: "api",
  baseQuery: baseQueryWithReauth,
  tagTypes: ["Auth", "User", "Post", "File", "Pipe", "Project"],
  endpoints: () => ({}),
})
