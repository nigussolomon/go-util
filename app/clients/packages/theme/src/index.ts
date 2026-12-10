export const THEME_KEY = "gopipe.theme"

export type Theme = "light" | "dark"

export function applyTheme(theme: Theme) {
  if (typeof document !== "undefined") {
    document.documentElement.dataset.theme = theme
  }
  if (typeof localStorage !== "undefined") {
    localStorage.setItem(THEME_KEY, theme)
  }
}

export function currentTheme(): Theme {
  if (typeof document !== "undefined") {
    const value = document.documentElement.dataset.theme
    if (value === "light" || value === "dark") return value
  }
  if (typeof localStorage !== "undefined") {
    const value = localStorage.getItem(THEME_KEY)
    if (value === "light" || value === "dark") return value
  }
  return "light"
}
