// Typed client for go-pipe's admin API and the host's go-auth endpoints.
// Pipe/Run field names mirror the Go JSON output; PipeDefinition uses json tags.

export interface Pipe {
  ID: string
  Name: string
  Version: number
  Status: string
  ProjectID?: string
}

export interface ProjectInfo {
  ID: string
  Name: string
  Description: string
  Color: string
  PipeCount: number
}

export interface RunCounts {
  Pulled: number
  Written: number
  Rejected: number
  Failed: number
}

export interface Run {
  ID: string
  PipeID: string
  Status: string
  Counts: RunCounts
  Watermark: string
  Error: string
  StartedAt: string
  FinishedAt: string
}

export interface PipeDefinition {
  version: number
  name: string
  description?: string
  source: { type: string; [key: string]: unknown }
  [key: string]: unknown
}

export interface AuditRecord {
  ID: string
  Action: string
  Entity: string
  EntityID: string
  Status: number
  Timestamp: string
  Details?: { Before?: unknown; After?: unknown }
}

export interface AuthUser {
  id?: string
  identifier?: string
  email?: string
  name?: string
  permissions?: string[]
  [key: string]: unknown
}

interface Envelope<T> {
  message?: string
  data: T
  status?: string
}

export interface TableInfo {
  name: string
  estimatedRows: number
}

export interface ColumnInfo {
  name: string
  type: string
  nullable: boolean
  primaryKey: boolean
}

export interface QueryResult {
  columns: string[]
  rows: any[][]
  rowCount: number
  truncated: boolean
  duration: string
}

interface ApiErrorBody {
  error?: string
  code?: string
}

interface RequestOptions {
  base?: string
  suppress401?: boolean
}

export class ApiRequestError extends Error {
  constructor(public readonly status: number, message: string) {
    super(message)
    this.name = 'ApiRequestError'
  }
}

let authToken = ''
let unauthorizedHandler: (() => void) | null = null

export function setUnauthorizedHandler(handler: () => void): void {
  unauthorizedHandler = handler
}

export function setAuthToken(token: string): void {
  authToken = token
  if (token) window.localStorage.setItem('gopipe.token', token)
  else window.localStorage.removeItem('gopipe.token')
}

export function loadAuthToken(): string {
  authToken = window.localStorage.getItem('gopipe.token') ?? ''
  return authToken
}

export function describeApiError(err: unknown): string {
  if (err instanceof ApiRequestError) {
    switch (err.status) {
      case 400: return `Invalid input: ${err.message}`
      case 401: return 'Authentication required'
      case 403: return 'Not authorized for this action'
      case 404: return 'Not found'
      case 409: return err.message
      case 413: return 'Upload too large'
      default: return `HTTP ${err.status}: ${err.message}`
    }
  }
  return err instanceof Error ? err.message : String(err)
}

// The SPA is served under <group>/ui; the pipe API is at <group> and go-auth at
// the parent of <group>. Derive both from the current path (no host config).
function apiBase(): string {
  const path = window.location.pathname
  const marker = path.lastIndexOf('/ui')
  const group = marker >= 0 ? path.slice(0, marker) : '/pipes'
  return group
}

function authBase(): string {
  const group = apiBase()
  return group.endsWith('/pipes') ? group.slice(0, -'/pipes'.length) : group
}

// The data explorer lives beside the pipe API, under the same group root.
function dataBase(): string {
  return authBase()
}

// Scope a data-explorer request to one pipe's namespace.
function withPipe(path: string, pipeId?: string): string {
  if (!pipeId) return path
  return path + (path.includes('?') ? '&' : '?') + 'pipeId=' + encodeURIComponent(pipeId)
}

async function request<T>(suffix: string, init?: RequestInit, opts?: RequestOptions): Promise<T> {
  const response = await fetch(`${opts?.base ?? apiBase()}${suffix}`, {
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...(authToken ? { Authorization: `Bearer ${authToken}` } : {}),
      ...(init?.headers ?? {}),
    },
  })
  // Read the error body once. A "Pipe..." error is a source/engine failure, not a
  // session expiry — it must never end the UI session even if a server returns 401.
  let errorBody: ApiErrorBody | null = null
  if (!response.ok) {
    try {
      errorBody = (await response.json()) as ApiErrorBody
    } catch {
      // non-JSON error body; keep the status message
    }
  }
  const isPipeError = /^Pipe[A-Z]/.test(errorBody?.error ?? '') || /^Pipe[A-Z]/.test(errorBody?.code ?? '')
  if (response.status === 401 && !opts?.suppress401 && !isPipeError) {
    unauthorizedHandler?.()
  }
  if (!response.ok) {
    let message = `HTTP ${response.status}`
    if (errorBody?.error) message = errorBody.error
    throw new ApiRequestError(response.status, message)
  }
  if (response.status === 204) return undefined as T
  return (await response.json()) as T
}

export const api = {
  login: (email: string, password: string) =>
    request<Envelope<{ accessToken: string; refreshToken: string; expiresIn: number }>>(
      '/auth/login',
      { method: 'POST', body: JSON.stringify({ email, password }) },
      { base: authBase(), suppress401: true },
    ),
  me: () =>
    request<Envelope<AuthUser>>('/auth/me', {}, { base: authBase(), suppress401: true }),

  listPipes: () => request<{ pipes: Pipe[] }>(''),
  getPipe: (id: string) => request<Pipe>(`/${encodeURIComponent(id)}`),
  listRuns: (id: string) => request<{ runs: Run[] }>(`/${encodeURIComponent(id)}/runs`),
  getDefinition: (id: string) => request<PipeDefinition>(`/${encodeURIComponent(id)}/definition`),
  updateDefinition: (id: string, definition: string) =>
    request<Pipe>(`/${encodeURIComponent(id)}/definition`, {
      method: 'PUT',
      body: definition,
      headers: { 'Content-Type': 'text/plain' },
    }),
  upload: (definition: string) =>
    request<Pipe>('', {
      method: 'POST',
      body: definition,
      headers: { 'Content-Type': 'text/plain' },
    }),
  enable: (id: string) => request<void>(`/${encodeURIComponent(id)}/enable`, { method: 'POST' }),
  disable: (id: string) => request<void>(`/${encodeURIComponent(id)}/disable`, { method: 'POST' }),
  run: (id: string) => request<Run>(`/${encodeURIComponent(id)}/run`, { method: 'POST' }),
  readAudit: (id: string, limit = 100) =>
    request<{ records: AuditRecord[] }>(`/${encodeURIComponent(id)}/audit?limit=${limit}`),
  listSecrets: (id: string) =>
    request<{ secrets: string[] }>(`/${encodeURIComponent(id)}/secrets`),
  setSecret: (id: string, key: string, value: string) =>
    request<void>(`/${encodeURIComponent(id)}/secrets/${encodeURIComponent(key)}`, {
      method: 'PUT',
      body: value,
      headers: { 'Content-Type': 'text/plain' },
    }),
  deleteSecret: (id: string, key: string) =>
    request<void>(`/${encodeURIComponent(id)}/secrets/${encodeURIComponent(key)}`, {
      method: 'DELETE',
    }),

  listProjects: () => request<{ projects: ProjectInfo[] }>('/projects', {}, { base: dataBase() }),
  createProject: (name: string, description: string, color: string) =>
    request<ProjectInfo>('/projects', {
      method: 'POST', body: JSON.stringify({ name, description, color }),
    }, { base: dataBase() }),
  updateProject: (id: string, name: string, description: string, color: string) =>
    request<ProjectInfo>(`/projects/${encodeURIComponent(id)}`, {
      method: 'PUT', body: JSON.stringify({ name, description, color }),
    }, { base: dataBase() }),
  deleteProject: (id: string) =>
    request<void>(`/projects/${encodeURIComponent(id)}`, { method: 'DELETE' }, { base: dataBase() }),
  assignPipe: (pipeId: string, projectId: string) =>
    request<Pipe>(`/pipes/${encodeURIComponent(pipeId)}/project`, {
      method: 'PUT', body: JSON.stringify({ projectId }),
    }, { base: dataBase() }),

  listTables: (pipeId?: string) =>
    request<{ tables: TableInfo[] }>(withPipe('/data/tables', pipeId), {}, { base: dataBase() }),
  tableSchema: (table: string, pipeId?: string) =>
    request<{ columns: ColumnInfo[] }>(withPipe(`/data/tables/${encodeURIComponent(table)}/schema`, pipeId), {}, { base: dataBase() }),
  tableRows: (table: string, limit: number, offset: number, orderBy = '', order = '', pipeId?: string) =>
    request<QueryResult>(
      withPipe(`/data/tables/${encodeURIComponent(table)}/rows?limit=${limit}&offset=${offset}&orderBy=${encodeURIComponent(orderBy)}&order=${encodeURIComponent(order)}`, pipeId),
      {}, { base: dataBase() },
    ),
  runQuery: (sql: string, pipeId?: string) =>
    request<QueryResult>(withPipe('/data/query', pipeId), {
      method: 'POST', body: JSON.stringify({ sql }),
    }, { base: dataBase() }),
}
