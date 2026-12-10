import { useCallback, useEffect, useState } from "react"

export type AppRoute = "/" | "/dashboard" | "/signout"

function readRoute(): AppRoute {
  if (window.location.pathname === "/signout") return "/signout"
  if (window.location.pathname === "/dashboard") return "/dashboard"
  return "/"
}

// Minimal History API routing keeps the template dependency-free. The Vite dev
// server and production SPA fallback both serve index.html for these paths.
export function useAppRoute() {
  const [route, setRoute] = useState<AppRoute>(readRoute)

  useEffect(() => {
    const onPopState = () => setRoute(readRoute())
    window.addEventListener("popstate", onPopState)
    return () => window.removeEventListener("popstate", onPopState)
  }, [])

  const navigate = useCallback((next: AppRoute, replace = false) => {
    if (window.location.pathname !== next) {
      if (replace) {
        window.history.replaceState({}, "", next)
      } else {
        window.history.pushState({}, "", next)
      }
    }
    setRoute(next)
  }, [])

  return { route, navigate }
}
