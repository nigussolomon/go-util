import {
  createApi,
  fetchBaseQuery,
  type BaseQueryFn,
  type FetchArgs,
  type FetchBaseQueryError,
} from "@reduxjs/toolkit/query/react"

/** Portal id sent with every request so the API can enforce portal/role rules. */
let portalId = ""

export function setPortalId(id: string) {
  portalId = id
}

/** Create one key per user intent and reuse it for retries of that intent. */
export function createIdempotencyKey(): string {
  if (globalThis.crypto?.randomUUID) return globalThis.crypto.randomUUID()
  if (globalThis.crypto?.getRandomValues) {
    const bytes = globalThis.crypto.getRandomValues(new Uint8Array(16))
    return Array.from(bytes, (byte) => byte.toString(16).padStart(2, "0")).join("")
  }
  throw new Error("Secure random source unavailable")
}

export function idempotencyHeaders(key: string): Record<string, string> {
  return key ? { "Idempotency-Key": key } : {}
}

function portalHeaders(): Record<string, string> {
  return portalId ? { "X-Portal-Id": portalId } : {}
}

const rawBaseQuery = fetchBaseQuery({
  baseUrl: "/api",
  credentials: "include",
  prepareHeaders: (headers) => {
    if (portalId) headers.set("X-Portal-Id", portalId)
    return headers
  },
})

let refreshPromise: Promise<boolean> | null = null
let authFailureHandler: (() => void) | null = null
let sessionKnownInvalid = false

/** Registered by AuthProvider so an auth failure can end the session in UI. */
export function setAuthFailureHandler(handler: (() => void) | null) {
  authFailureHandler = handler
}

/** Called after a successful login or logout to reset the refresh gate. */
export function markSessionValid() {
  sessionKnownInvalid = false
}

export function markSessionInvalid() {
  sessionKnownInvalid = true
}

function requestUrl(args: string | FetchArgs): string {
  return typeof args === "string" ? args : args.url
}

// These endpoints must never trigger a refresh themselves, otherwise a failed
// login/refresh produces an endless chain of 401s.
function isAuthProbe(url: string) {
  return (
    url.startsWith("/auth/login") ||
    url.startsWith("/auth/refresh") ||
    url.startsWith("/auth/register") ||
    url.startsWith("/auth/otp/login") ||
    url.startsWith("/auth/verify") ||
    url.startsWith("/auth/mfa/recover") ||
    url.startsWith("/auth/password-reset/reset") ||
    url.startsWith("/auth/logout")
  )
}

function refreshSession() {
  if (!refreshPromise) {
    refreshPromise = (async () => {
      try {
        const response = await fetch("/api/auth/refresh", {
          method: "POST",
          credentials: "include",
          headers: { "Content-Type": "application/json", ...portalHeaders() },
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

let lastPermissionsHash = ""
let lastPermInvalidateAt = 0

function maybeInvalidatePermissions(
  meta: unknown,
  status: number | string | undefined,
  dispatch: (action: unknown) => unknown,
) {
  const response = (meta as { response?: Response } | undefined)?.response
  const nextHash = response?.headers?.get("X-Permissions-Hash") ?? ""
  const hashChanged = nextHash !== "" && lastPermissionsHash !== "" && nextHash !== lastPermissionsHash
  if (nextHash !== "") {
    lastPermissionsHash = nextHash
  }
  if (hashChanged || status === 403) {
    const now = Date.now()
    if (now - lastPermInvalidateAt > 500) {
      lastPermInvalidateAt = now
      dispatch(api.util.invalidateTags(["Auth"]))
    }
  }
}

export const baseQueryWithReauth: BaseQueryFn<string | FetchArgs, unknown, FetchBaseQueryError> = async (
  args,
  baseQueryApi,
  extraOptions,
) => {
  let result = await rawBaseQuery(args, baseQueryApi, extraOptions)
  if (result.error?.status === 401) {
    const url = requestUrl(args)
    if (!isAuthProbe(url) && !sessionKnownInvalid) {
      if (await refreshSession()) {
        result = await rawBaseQuery(args, baseQueryApi, extraOptions)
        markSessionValid()
      } else {
        sessionKnownInvalid = true
        lastPermissionsHash = ""
        authFailureHandler?.()
      }
    } else if (!isAuthProbe(url)) {
      sessionKnownInvalid = true
      lastPermissionsHash = ""
      authFailureHandler?.()
    }
  }
  const url = requestUrl(args)
  if (!isAuthProbe(url)) {
    maybeInvalidatePermissions(result.meta, result.error?.status, baseQueryApi.dispatch)
  }
  return result
}

export const api = createApi({
  reducerPath: "api",
  baseQuery: baseQueryWithReauth,
  tagTypes: ["Auth", "User", "Role", "Permission", "Post", "File", "Pipe", "Project", "Audit", "Notification"],
  endpoints: () => ({}),
})
