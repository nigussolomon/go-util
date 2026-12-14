import { useCallback, useSyncExternalStore } from "react"

import { isRouteAllowed } from "@workspace/auth"

export type AppRoute =
  | "/"
  | "/dashboard"
  | "/users"
  | "/access-control"
  | "/audit-logs"
  | "/observability"
  | "/files"
  | "/keys"
  | "/settings"
  | "/forgot-password"
  | "/reset-password"
  | "/recover-mfa"
  | "/signout"

function readRoute(): AppRoute {
  const path = window.location.pathname
  if (path === "/signout") return "/signout"
  if (path === "/dashboard") return "/dashboard"
  if (path === "/users") return "/users"
  if (path === "/access-control") return "/access-control"
  if (path === "/audit-logs") return "/audit-logs"
  if (path === "/observability") return "/observability"
  if (path === "/files") return "/files"
  if (path === "/keys") return "/keys"
  if (path === "/settings") return "/settings"
  if (path === "/forgot-password") return "/forgot-password"
  if (path === "/reset-password") return "/reset-password"
  if (path === "/recover-mfa") return "/recover-mfa"
  return "/"
}

// Single module-level store so every useAppRoute() call shares one route.
let current = readRoute()
const listeners = new Set<() => void>()

function notify() {
  for (const listener of listeners) listener()
}

if (typeof window !== "undefined") {
  window.addEventListener("popstate", () => {
    current = readRoute()
    notify()
  })
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

export function useAppRoute() {
  const route = useSyncExternalStore(subscribe, () => current)
  const navigate = useCallback(
    (next: AppRoute, replace = false) => {
      if (current === next) return
      if (!isRouteAllowed(next)) return
      if (window.location.pathname !== next) {
        if (replace) {
          window.history.replaceState({}, "", next)
        } else {
          window.history.pushState({}, "", next)
        }
      }
      current = next
      notify()
    },
    [],
  )
  return { route, navigate }
}
