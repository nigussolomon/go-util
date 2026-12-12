"use client"

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  type ReactNode,
} from "react"

import { useAuth } from "./context"

type RouteAccessValue = {
  /** True when the current user may open the path. */
  canRoute: (path: string) => boolean
  /** Permission required by a path, if any. */
  permissionFor: (path: string) => string | undefined
}

const RouteAccessContext = createContext<RouteAccessValue | null>(null)

let routeGuard: ((path: string) => boolean) | null = null

/** Installed by RouteAccessProvider and consulted by each app router. */
export function setRouteGuard(guard: ((path: string) => boolean) | null) {
  routeGuard = guard
}

export function isRouteAllowed(path: string) {
  return routeGuard ? routeGuard(path) : true
}

/** Central route permission registry. Used by the router guard and sidebars. */
export function RouteAccessProvider({
  permissions,
  publicPaths = [],
  children,
}: {
  permissions: Record<string, string | undefined>
  publicPaths?: string[]
  children: ReactNode
}) {
  const { hasPermission } = useAuth()

  const permissionFor = useCallback(
    (path: string) => permissions[path],
    [permissions],
  )

  const canRoute = useCallback(
    (path: string) => {
      if (publicPaths.includes(path)) return true
      const permission = permissions[path]
      if (!permission) return true
      return hasPermission(permission)
    },
    [hasPermission, permissions, publicPaths],
  )

  useEffect(() => {
    setRouteGuard(canRoute)
    return () => setRouteGuard(null)
  }, [canRoute])

  const value = useMemo(
    () => ({ canRoute, permissionFor }),
    [canRoute, permissionFor],
  )

  return (
    <RouteAccessContext.Provider value={value}>
      {children}
    </RouteAccessContext.Provider>
  )
}

export function useRouteAccess() {
  const value = useContext(RouteAccessContext)
  if (!value) {
    throw new Error("useRouteAccess must be used inside RouteAccessProvider")
  }
  return value
}
