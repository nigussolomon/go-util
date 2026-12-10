export type Tokens = { accessToken: string; refreshToken: string }

let accessToken = ""
let refreshToken = ""

export function setTokens(tokens: Tokens) {
  accessToken = tokens.accessToken
  refreshToken = tokens.refreshToken
  if (typeof localStorage !== "undefined") {
    localStorage.setItem("gopipe.refreshToken", tokens.refreshToken)
  }
}

export function clearTokens() {
  accessToken = ""
  refreshToken = ""
  if (typeof localStorage !== "undefined") {
    localStorage.removeItem("gopipe.refreshToken")
  }
}

export function getAccessToken() {
  return accessToken
}

export function getRefreshToken() {
  if (!refreshToken && typeof localStorage !== "undefined") {
    refreshToken = localStorage.getItem("gopipe.refreshToken") || ""
  }
  return refreshToken
}

export function hasAccessToken() {
  return Boolean(getAccessToken())
}

type MaybeEnvelope = {
  data?: { accessToken?: string; refreshToken?: string; tokens?: { accessToken?: string; refreshToken?: string } }
  accessToken?: string
  refreshToken?: string
}

export function extractTokens(payload: unknown): Tokens | null {
  const body = payload as MaybeEnvelope | null
  if (!body) return null
  const access = body.data?.accessToken ?? body.data?.tokens?.accessToken ?? body.accessToken
  const refresh = body.data?.refreshToken ?? body.data?.tokens?.refreshToken ?? body.refreshToken
  if (!access || !refresh) return null
  const tokens = { accessToken: access, refreshToken: refresh }
  setTokens(tokens)
  return tokens
}
