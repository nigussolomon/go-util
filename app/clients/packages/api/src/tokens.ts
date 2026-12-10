// Session cookies are httpOnly and managed by go-auth. The browser sends them
// automatically; the client never reads or stores tokens in JS.

export type Tokens = { accessToken: string; refreshToken: string }

export function setTokens(_tokens: Tokens) {
  // No-op: cookies are set by the server.
}

export function clearTokens() {
  // No-op: logout clears cookies on the server.
}

export function getAccessToken() {
  return ""
}

export function getRefreshToken() {
  return ""
}

export function hasAccessToken() {
  // Cannot read httpOnly cookies. AuthProvider always checks /auth/me on load.
  return true
}

export function extractTokens(_payload: unknown): Tokens | null {
  return null
}
