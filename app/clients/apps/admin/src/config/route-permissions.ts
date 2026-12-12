import { portalConfig } from "./client-config"

const defaults: Record<string, string | undefined> = {
  "/dashboard": undefined,
  "/settings": undefined,
}

/** Every defined route's permission, derived from the portal config. */
export const ROUTE_PERMISSIONS: Record<string, string | undefined> = {
  ...defaults,
  ...Object.fromEntries(
    portalConfig.navigation
      .flatMap((section) => section.items)
      .map((item) => [item.url, item.permission]),
  ),
}

export const PUBLIC_PATHS = [
  "/",
  "/signout",
  "/register",
  "/forgot-password",
  "/reset-password",
  "/recover-mfa",
]
