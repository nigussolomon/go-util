import { useCallback, useSyncExternalStore } from "react"

import { isRouteAllowed } from "@workspace/auth"

export type AppRoute =
  | "/"
  | "/dashboard"
  | "/settings"
  | "/register"
  | "/forgot-password"
  | "/reset-password"
  | "/recover-mfa"
  | "/signout"

function readRoute(): AppRoute {
  const path = window.location.pathname
  if (path === "/settings") return "/settings"
  if (path === "/register") return "/register"
  if (path === "/forgot-password") return "/forgot-password"
  if (path === "/reset-password") return "/reset-password"
  if (path === "/recover-mfa") return "/recover-mfa"
  if (path === "/signout") return "/signout"
  if (path === "/dashboard") return "/dashboard"
  return "/"
}

let current = readRoute()
const listeners = new Set<() => void>()

if (typeof window !== "undefined") {
  window.addEventListener("popstate", () => {
    current = readRoute()
    listeners.forEach((listener) => listener())
  })
}

export function useAppRoute() {
  const route = useSyncExternalStore(
    (listener) => {
      listeners.add(listener)
      return () => listeners.delete(listener)
    },
    () => current,
  )
  const navigate = useCallback((next: AppRoute, replace = false) => {
    if (current === next) return
    if (!isRouteAllowed(next)) return
    if (window.location.pathname !== next) {
      if (replace) window.history.replaceState({}, "", next)
      else window.history.pushState({}, "", next)
    }
    current = next
    listeners.forEach((listener) => listener())
  }, [])
  return { route, navigate }
}
