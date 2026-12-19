// Typed client for go-bot's management API and the host's go-auth endpoints.
// All app-to-server calls go through this module; no component calls fetch.

export interface Bot {
  id: string
  channel: string
  name: string
  slug: string
  metadata?: unknown
  enabled: boolean
  createdAt: string
  updatedAt: string
}

export interface Provisioning extends Bot {
  webhookPath: string
  webhookUrl?: string
  secretToken: string
}

export interface QueueStatus {
  pending: number
  processing: number
  done: number
  failed: number
  depth: number
  oldestAgeNs: number
}

export interface UpdateItem {
  id: string
  updateId: string
  channel: string
  status: string
  attempts: number
  lastError?: string
  availableAt: string
  createdAt: string
  finishedAt?: string
}

export interface AuditRecord {
  ID: string
  Action: string
  Entity: string
  EntityID: string
  Status: number
  Timestamp: string
}

export interface AuthUser {
  id?: string
  identifier?: string
  email?: string
  name?: string
  permissions?: string[]
}

interface Envelope<T> {
  status?: string
  data?: T
  message?: string
  code?: string
}

export class ApiRequestError extends Error {
  constructor(
    readonly status: number,
    message: string,
    readonly code?: string,
  ) {
    super(message)
    this.name = 'ApiRequestError'
  }
}

let unauthorizedHandler: (() => void) | null = null

export function setUnauthorizedHandler(handler: () => void): void {
  unauthorizedHandler = handler
}

export function describeApiError(err: unknown): string {
  if (err instanceof ApiRequestError) {
    if (err.code === 'BOT_AUDIT_UNAVAILABLE') return 'Audit log is not configured'
    if (err.status === 401) return 'Authentication required'
    if (err.status === 403) return 'You do not have permission for this action'
    if (err.status === 404) return 'Not found'
    if (err.status === 429) return 'Too many requests'
    return err.message || `HTTP ${err.status}`
  }
  return err instanceof Error ? err.message : String(err)
}

// The SPA is served under <group>/bots/ui; the bot API is at <group>/bots and
// go-auth lives at the parent of <group>/bots. Derive both from the path.
function apiBase(): string {
  const path = window.location.pathname
  const marker = path.lastIndexOf('/ui')
  return marker >= 0 ? path.slice(0, marker) : '/bots'
}

export function authBase(): string {
  const group = apiBase()
  return group.endsWith('/bots') ? group.slice(0, -'/bots'.length) : group
}

interface RequestOptions {
  base?: string
  suppress401?: boolean
}

async function request<T>(suffix: string, init?: RequestInit, opts?: RequestOptions): Promise<T> {
  const response = await fetch(`${opts?.base ?? apiBase()}${suffix}`, {
    ...init,
    credentials: 'same-origin',
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
  })
  if (response.status === 401 && !opts?.suppress401) unauthorizedHandler?.()
  if (response.status === 204) return undefined as T

  let body: Envelope<T> | null = null
  try {
    body = (await response.json()) as Envelope<T>
  } catch {
    body = null
  }
  if (!response.ok) {
    throw new ApiRequestError(response.status, body?.message ?? `HTTP ${response.status}`, body?.code)
  }
  if (body && Object.prototype.hasOwnProperty.call(body, 'data') && body.data !== undefined) {
    return body.data as T
  }
  return body as unknown as T
}

interface ListResult<T> {
  items: T[]
  total: number
}

export interface LoginResult {
  accessToken?: string
  refreshToken?: string
  expiresIn?: number
  mfaRequired?: boolean
}

export const api = {
  login: (email: string, password: string) =>
    request<LoginResult>(
      '/auth/login',
      { method: 'POST', body: JSON.stringify({ email, password }) },
      { base: authBase(), suppress401: true },
    ),
  logout: () =>
    request<void>('/auth/logout', { method: 'POST' }, { base: authBase(), suppress401: true }),
  me: () => request<AuthUser>('/auth/me', {}, { base: authBase(), suppress401: true }),

  listBots: () => request<ListResult<Bot>>(''),
  createBot: (input: { name: string; channel: string; token: string; metadata?: unknown }) =>
    request<Provisioning>('', { method: 'POST', body: JSON.stringify(input) }),
  getBot: (id: string) => request<Bot>(`/${encodeURIComponent(id)}`),
  updateBot: (id: string, input: { name?: string; enabled?: boolean; metadata?: unknown }) =>
    request<Bot>(`/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(input) }),
  deleteBot: (id: string) => request<void>(`/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  rotateSecret: (id: string) =>
    request<Provisioning>(`/${encodeURIComponent(id)}/rotate-secret`, { method: 'POST', body: '{}' }),

  queueStatus: (id: string) => request<QueueStatus>(`/${encodeURIComponent(id)}/queue`),
  updates: (id: string, opts?: { status?: string; limit?: number; offset?: number }) => {
    const params = new URLSearchParams()
    if (opts?.status) params.set('status', opts.status)
    if (opts?.limit !== undefined) params.set('limit', String(opts.limit))
    if (opts?.offset !== undefined) params.set('offset', String(opts.offset))
    const qs = params.toString()
    return request<ListResult<UpdateItem>>(`/${encodeURIComponent(id)}/updates${qs ? `?${qs}` : ''}`)
  },
  retryUpdate: (id: string, updateID: string) =>
    request<void>(`/${encodeURIComponent(id)}/updates/${encodeURIComponent(updateID)}/retry`, {
      method: 'POST',
      body: '{}',
    }),
  discardUpdate: (id: string, updateID: string) =>
    request<void>(`/${encodeURIComponent(id)}/updates/${encodeURIComponent(updateID)}/discard`, {
      method: 'POST',
      body: '{}',
    }),
  audit: (id: string) =>
    request<{ records: AuditRecord[] }>(`/${encodeURIComponent(id)}/audit`),
  send: (id: string, chatID: string, text: string, parseMode?: string) =>
    request<void>(`/${encodeURIComponent(id)}/send`, {
      method: 'POST',
      body: JSON.stringify({ chatId: chatID, text, ...(parseMode ? { parseMode } : {}) }),
    }),
}
