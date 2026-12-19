export const THEME_KEY = "theme"

export type Theme = "light" | "dark"
export type ThemePreference = Theme | "system"

function resolveTheme(theme: ThemePreference): Theme {
  if (theme === "light" || theme === "dark") return theme
  if (
    typeof window !== "undefined" &&
    window.matchMedia("(prefers-color-scheme: dark)").matches
  ) {
    return "dark"
  }
  return "light"
}

export function applyTheme(
  theme: ThemePreference,
  storageKey = THEME_KEY,
  options?: { persist?: boolean },
) {
  const resolved = resolveTheme(theme)
  if (typeof document !== "undefined") {
    const root = document.documentElement
    root.classList.remove("light", "dark")
    root.classList.add(resolved)
    root.dataset.theme = resolved
  }
  if ((options?.persist ?? true) && typeof localStorage !== "undefined") {
    localStorage.setItem(storageKey, theme)
  }
}

export function currentTheme(
  storageKey = THEME_KEY,
  fallback: ThemePreference = "system",
): ThemePreference {
  if (typeof localStorage !== "undefined") {
    const value = localStorage.getItem(storageKey)
    if (value === "light" || value === "dark" || value === "system") return value
  }
  if (typeof document !== "undefined") {
    const value = document.documentElement.dataset.theme
    if (value === "light" || value === "dark") return value
    if (document.documentElement.classList.contains("dark")) return "dark"
    if (document.documentElement.classList.contains("light")) return "light"
  }
  return fallback
}
