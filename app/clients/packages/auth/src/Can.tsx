import type { ReactNode } from "react"

import { useAuth } from "./context"

type CanOptions = {
  /** Mark the guarded action as a mutation — always denied while impersonating. */
  mutation?: boolean
}

export function useCan(permission: string, options: CanOptions = {}) {
  const { hasPermission, impersonating } = useAuth()
  if (impersonating && options.mutation) return false
  return hasPermission(permission)
}

export function useCanAny(permissions: string[], options: CanOptions = {}) {
  const { hasPermission, impersonating } = useAuth()
  if (impersonating && options.mutation) return false
  return permissions.some((permission) => hasPermission(permission))
}

export function useCanAll(permissions: string[], options: CanOptions = {}) {
  const { hasPermission, impersonating } = useAuth()
  if (impersonating && options.mutation) return false
  return permissions.every((permission) => hasPermission(permission))
}

/** Render children only when the current user may perform the action. */
export function Can({
  permission,
  mutation,
  fallback = null,
  children,
}: CanOptions & { permission: string; fallback?: ReactNode; children: ReactNode }) {
  return useCan(permission, { mutation }) ? <>{children}</> : <>{fallback}</>
}

export function CanAny({
  permissions,
  mutation,
  fallback = null,
  children,
}: CanOptions & { permissions: string[]; fallback?: ReactNode; children: ReactNode }) {
  return useCanAny(permissions, { mutation }) ? <>{children}</> : <>{fallback}</>
}

export function CanAll({
  permissions,
  mutation,
  fallback = null,
  children,
}: CanOptions & { permissions: string[]; fallback?: ReactNode; children: ReactNode }) {
  return useCanAll(permissions, { mutation }) ? <>{children}</> : <>{fallback}</>
}
