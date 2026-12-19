import { useCallback, useEffect, useMemo, useState, type FormEvent } from 'react'
import {
  Activity, AlertCircle, AlertTriangle, Check, Copy, Info, KeyRound,
  Loader2, Power, PowerOff, RefreshCw, RotateCw, Save, ScrollText,
  Search, Send, Settings, Trash2, X,
} from 'lucide-react'
import {
  api,
  authBase,
  describeApiError,
  ApiRequestError,
  type AuditRecord,
  type Bot,
  type Provisioning,
  type QueueStatus,
  type UpdateItem,
} from '../api/client'
import Dropdown from './Dropdown'
import { useToast } from './Toast'
import { formatAgeNs, formatTimestamp } from '../utils/format'

export type DetailTab = 'overview' | 'queue' | 'audit'
type UpdateFilter = '' | 'pending' | 'processing' | 'done' | 'failed' | 'discarded'
type AuditBand = 'all' | '2xx' | 'err'

function hasMetadataKeys(value: unknown): boolean {
  return value !== null && typeof value === 'object' && !Array.isArray(value) && Object.keys(value).length > 0
}

function formatMetadata(value: unknown): string {
  if (value === null || value === undefined) return ''
  if (typeof value === 'object' && !Array.isArray(value) && Object.keys(value).length === 0) return ''
  return JSON.stringify(value, null, 2)
}

interface Props {
  id: string
  tab: DetailTab
  onTabChange: (tab: DetailTab) => void
  onBotChanged: (bot: Bot) => void
  onBotDeleted: (id: string) => void
}

function httpStatusClass(code: number): string {
  if (code >= 200 && code < 300) return 'http-ok'
  if (code >= 400 && code < 500) return 'http-warn'
  if (code >= 500) return 'http-err'
  return 'http-neutral'
}

export default function BotDetail({ id, tab, onTabChange, onBotChanged, onBotDeleted }: Props) {
  const { notify } = useToast()

  const [bot, setBot] = useState<Bot | null>(null)
  const [loadingBot, setLoadingBot] = useState(true)
  const [name, setName] = useState('')
  const [metadata, setMetadata] = useState('')
  const [metaError, setMetaError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const [toggling, setToggling] = useState(false)

  const [status, setStatus] = useState<QueueStatus | null>(null)
  const [updates, setUpdates] = useState<UpdateItem[]>([])
  const [updateFilter, setUpdateFilter] = useState<UpdateFilter>('')
  const [loadingQueue, setLoadingQueue] = useState(false)
  const [actingUpdateId, setActingUpdateId] = useState<string | null>(null)

  const [records, setRecords] = useState<AuditRecord[]>([])
  const [loadingAudit, setLoadingAudit] = useState(false)
  const [auditUnavailable, setAuditUnavailable] = useState(false)
  const [auditQuery, setAuditQuery] = useState('')
  const [auditBand, setAuditBand] = useState<AuditBand>('all')

  const [error, setError] = useState<string | null>(null)
  const [copiedKey, setCopiedKey] = useState<string | null>(null)

  // Modals
  const [confirmRotate, setConfirmRotate] = useState(false)
  const [rotating, setRotating] = useState(false)
  const [rotateResult, setRotateResult] = useState<Provisioning | null>(null)

  const [confirmDelete, setConfirmDelete] = useState(false)
  const [deleting, setDeleting] = useState(false)

  const [sendOpen, setSendOpen] = useState(false)
  const [chatID, setChatID] = useState('')
  const [parseMode, setParseMode] = useState('')
  const [text, setText] = useState('')
  const [sending, setSending] = useState(false)
  const [confirmDiscard, setConfirmDiscard] = useState<string | null>(null)

  useEffect(() => {
    let active = true
    setBot(null)
    setStatus(null)
    setUpdates([])
    setRecords([])
    setMetaError(null)
    setConfirmDelete(false)
    setConfirmRotate(false)
    setRotateResult(null)
    setSendOpen(false)
    setConfirmDiscard(null)
    setLoadingBot(true)
    setError(null)
    api.getBot(id)
      .then((loaded) => {
        if (!active) return
        setBot(loaded)
        setName(loaded.name)
        setMetadata(formatMetadata(loaded.metadata))
      })
      .catch((err: unknown) => { if (active) setError(describeApiError(err)) })
      .finally(() => { if (active) setLoadingBot(false) })
    return () => { active = false }
  }, [id])

  const loadQueue = useCallback(async (filter: UpdateFilter = updateFilter) => {
    setLoadingQueue(true)
    setError(null)
    try {
      const [queue, list] = await Promise.all([
        api.queueStatus(id),
        api.updates(id, filter ? { status: filter } : undefined),
      ])
      setStatus(queue)
      setUpdates(list.items ?? [])
    } catch (err) {
      setError(describeApiError(err))
    } finally {
      setLoadingQueue(false)
    }
  }, [id, updateFilter])

  useEffect(() => {
    if (tab !== 'queue') return
    void loadQueue(updateFilter)
  }, [tab, updateFilter, loadQueue])

  const loadAudit = useCallback(async () => {
    setLoadingAudit(true)
    setAuditUnavailable(false)
    setError(null)
    try {
      const result = await api.audit(id)
      setRecords(result.records ?? [])
    } catch (err) {
      if (err instanceof ApiRequestError && err.code === 'BOT_AUDIT_UNAVAILABLE') {
        setAuditUnavailable(true)
      } else {
        setError(describeApiError(err))
      }
    } finally {
      setLoadingAudit(false)
    }
  }, [id])

  useEffect(() => {
    if (tab !== 'audit') return
    void loadAudit()
  }, [tab, loadAudit])

  const filteredAudit = useMemo(() => {
    const q = auditQuery.trim().toLowerCase()
    return records.filter((r) => {
      if (auditBand === '2xx' && (r.Status < 200 || r.Status >= 300)) return false
      if (auditBand === 'err' && r.Status < 400) return false
      if (!q) return true
      return (
        r.Action.toLowerCase().includes(q) ||
        r.Entity.toLowerCase().includes(q) ||
        String(r.Status).includes(q)
      )
    })
  }, [records, auditQuery, auditBand])

  async function copyText(key: string, value: string, label: string) {
    try {
      await navigator.clipboard.writeText(value)
      setCopiedKey(key)
      notify(`${label} copied`, 'success')
      window.setTimeout(() => setCopiedKey((prev) => (prev === key ? null : prev)), 1600)
    } catch {
      notify('Clipboard unavailable', 'error')
    }
  }

  async function saveOverview(event: FormEvent) {
    event.preventDefault()
    setMetaError(null)
    let parsedMeta: unknown = undefined
    if (metadata.trim()) {
      try {
        parsedMeta = JSON.parse(metadata)
      } catch {
        setMetaError('Metadata must be valid JSON.')
        return
      }
    } else if (hasMetadataKeys(bot?.metadata)) {
      parsedMeta = {}
    }
    setSaving(true)
    try {
      const updated = await api.updateBot(id, {
        name: name.trim(),
        ...(parsedMeta !== undefined ? { metadata: parsedMeta } : {}),
      })
      setBot(updated)
      setMetadata(formatMetadata(updated.metadata))
      onBotChanged(updated)
      notify('Bot configuration saved', 'success')
    } catch (err) {
      notify(describeApiError(err), 'error')
    } finally {
      setSaving(false)
    }
  }

  async function toggleEnabled() {
    if (!bot) return
    setToggling(true)
    try {
      const updated = await api.updateBot(id, { enabled: !bot.enabled })
      setBot(updated)
      onBotChanged(updated)
      notify(updated.enabled ? `Enabled ${updated.name}` : `Disabled ${updated.name}`, 'info')
    } catch (err) {
      notify(describeApiError(err), 'error')
    } finally {
      setToggling(false)
    }
  }

  async function rotateSecret() {
    setRotating(true)
    try {
      const res = await api.rotateSecret(id)
      setConfirmRotate(false)
      setRotateResult(res)
      notify('Webhook secret rotated', 'success')
    } catch (err) {
      notify(describeApiError(err), 'error')
    } finally {
      setRotating(false)
    }
  }

  async function deleteBot() {
    setDeleting(true)
    try {
      await api.deleteBot(id)
      setConfirmDelete(false)
      notify(`Deleted ${bot?.name ?? 'bot'}`, 'info')
      onBotDeleted(id)
    } catch (err) {
      notify(describeApiError(err), 'error')
    } finally {
      setDeleting(false)
    }
  }

  async function sendTest(event: FormEvent) {
    event.preventDefault()
    setSending(true)
    try {
      await api.send(id, chatID.trim(), text, parseMode || undefined)
      setSendOpen(false)
      setText('')
      notify('Test message sent', 'success')
    } catch (err) {
      notify(describeApiError(err), 'error')
    } finally {
      setSending(false)
    }
  }

  async function actOnUpdate(updateID: string, action: 'retry' | 'discard') {
    setActingUpdateId(updateID)
    try {
      if (action === 'retry') await api.retryUpdate(id, updateID)
      else await api.discardUpdate(id, updateID)
      await loadQueue(updateFilter)
      notify(action === 'retry' ? 'Update requeued for retry' : 'Update discarded', 'success')
    } catch (err) {
      notify(describeApiError(err), 'error')
    } finally {
      setActingUpdateId(null)
    }
  }

  if (loadingBot && !bot) {
    return (
      <div className="inline-loading">
        <Loader2 size={16} className="spin" />
        <span>Loading bot…</span>
      </div>
    )
  }

  if (!bot) {
    return (
      <div className="banner error" role="alert">
        <AlertCircle size={15} />
        <div className="banner-body">{error || 'Bot not found.'}</div>
      </div>
    )
  }

  const webhookPath = `${authBase()}/webhook/${bot.channel}/${bot.slug}`

  return (
    <section>
      <div className="page-header">
        <div className="page-title-block">
          <div className="page-title-group">
            <h1 className="page-title">{bot.name}</h1>
            <span className="badge orange">{bot.channel}</span>
            <span className={`badge ${bot.enabled ? 'enabled' : 'disabled'}`}>
              <span className={`dot ${bot.enabled ? 'enabled' : 'disabled'}`} aria-hidden="true" />
              {bot.enabled ? 'enabled' : 'disabled'}
            </span>
          </div>
          <p className="page-subtitle mono">{bot.id}</p>
        </div>

        <div className="row">
          <button type="button" className="secondary" disabled={toggling} onClick={toggleEnabled}>
            {toggling ? (
              <Loader2 size={14} className="spin" />
            ) : bot.enabled ? (
              <PowerOff size={14} />
            ) : (
              <Power size={14} />
            )}
            <span>{bot.enabled ? 'Disable' : 'Enable'}</span>
          </button>
          <button type="button" className="primary" onClick={() => setSendOpen(true)}>
            <Send size={14} />
            <span>Send test</span>
          </button>
        </div>
      </div>

      {error && (
        <div className="banner error" role="alert">
          <AlertCircle size={15} />
          <div className="banner-body">{error}</div>
          <button
            type="button"
            className="btn-ghost btn-icon btn-sm"
            aria-label="Dismiss error"
            onClick={() => setError(null)}
          >
            <X size={13} />
          </button>
        </div>
      )}

      <nav className="cf-tabs" aria-label="Bot sections">
        <button type="button" className={tab === 'overview' ? 'active' : ''} onClick={() => onTabChange('overview')}>
          <Settings size={14} />
          <span>Overview</span>
        </button>
        <button type="button" className={tab === 'queue' ? 'active' : ''} onClick={() => onTabChange('queue')}>
          <Activity size={14} />
          <span>Queue &amp; Updates</span>
        </button>
        <button type="button" className={tab === 'audit' ? 'active' : ''} onClick={() => onTabChange('audit')}>
          <ScrollText size={14} />
          <span>Audit Log</span>
        </button>
      </nav>

      {/* ==================== OVERVIEW TAB ==================== */}
      {tab === 'overview' && (
        <>
          <div className="detail-grid" style={{ marginBottom: '18px' }}>
            <form className="card" onSubmit={saveOverview}>
              <div className="card-header">
                <h2>Configuration</h2>
              </div>
              <p className="card-desc">Update the display name or arbitrary JSON metadata attached to this bot.</p>

              <div className="field">
                <label htmlFor="detail-name">Name</label>
                <input
                  id="detail-name"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  required
                />
              </div>

              <div className="field">
                <label htmlFor="detail-meta">Metadata (JSON)</label>
                <textarea
                  id="detail-meta"
                  className="mono-input"
                  placeholder='{"environment": "production"}'
                  value={metadata}
                  onChange={(e) => { setMetadata(e.target.value); setMetaError(null) }}
                />
                {metaError && <span className="field-error">{metaError}</span>}
              </div>

              <div className="row">
                <button type="submit" className="primary" disabled={saving || !name.trim()}>
                  {saving ? <Loader2 size={14} className="spin" /> : <Save size={14} />}
                  <span>{saving ? 'Saving…' : 'Save changes'}</span>
                </button>
              </div>
            </form>

            <div className="card">
              <div className="card-header">
                <h2>Webhook integration</h2>
              </div>
              <p className="card-desc">
                Configure your {bot.channel} provider with this path and the secret token shown at creation or rotation.
              </p>

              <div className="field">
                <span className="field-label">Routing slug</span>
                <div className="secret-box">
                  <span>{bot.slug}</span>
                  <button
                    type="button"
                    className="btn-ghost btn-icon btn-sm"
                    title="Copy slug"
                    onClick={() => copyText('slug', bot.slug, 'Routing slug')}
                  >
                    {copiedKey === 'slug' ? <Check size={13} /> : <Copy size={13} />}
                  </button>
                </div>
              </div>

              <div className="field">
                <span className="field-label">Webhook path</span>
                <div className="secret-box">
                  <span>{webhookPath}</span>
                  <button
                    type="button"
                    className="btn-ghost btn-icon btn-sm"
                    title="Copy webhook path"
                    onClick={() => copyText('path', webhookPath, 'Webhook path')}
                  >
                    {copiedKey === 'path' ? <Check size={13} /> : <Copy size={13} />}
                  </button>
                </div>
              </div>

              <div className="meta-grid">
                <div className="meta-item">
                  <span className="meta-label">Created</span>
                  <span className="meta-value" title={bot.createdAt}>{formatTimestamp(bot.createdAt)}</span>
                </div>
                <div className="meta-item">
                  <span className="meta-label">Last updated</span>
                  <span className="meta-value" title={bot.updatedAt}>{formatTimestamp(bot.updatedAt)}</span>
                </div>
              </div>

              <p className="card-hint">
                Note: <code>go-bot</code> never calls <code>setWebhook</code> automatically — operators register the URL and secret manually.
              </p>
            </div>
          </div>

          <div className="card danger-card">
            <div className="card-header">
              <h2>Security &amp; danger zone</h2>
            </div>

            <div className="danger-row">
              <div>
                <strong>Rotate webhook secret</strong>
                <span>Generates a new secret token immediately. Requests signed with the previous secret will be rejected.</span>
              </div>
              <button type="button" className="secondary" onClick={() => setConfirmRotate(true)}>
                <KeyRound size={14} />
                <span>Rotate secret</span>
              </button>
            </div>

            <div className="danger-row">
              <div>
                <strong>Delete this bot</strong>
                <span>Permanently deletes the bot configuration, encrypted token, and all queued updates.</span>
              </div>
              <button type="button" className="btn-danger" onClick={() => setConfirmDelete(true)}>
                <Trash2 size={14} />
                <span>Delete bot</span>
              </button>
            </div>
          </div>
        </>
      )}

      {/* ==================== QUEUE & UPDATES TAB ==================== */}
      {tab === 'queue' && (
        <>
          <div className="stat-grid">
            <div className="stat-card">
              <span className="stat-label">Pending</span>
              <span className="stat-value">{(status?.pending ?? 0).toLocaleString()}</span>
              <span className="stat-sub">Depth: {(status?.depth ?? 0).toLocaleString()}</span>
            </div>
            <div className="stat-card">
              <span className="stat-label">Processing</span>
              <span className="stat-value">{(status?.processing ?? 0).toLocaleString()}</span>
              <span className="stat-sub">In-flight workers</span>
            </div>
            <div className="stat-card">
              <span className="stat-label">Done</span>
              <span className="stat-value">{(status?.done ?? 0).toLocaleString()}</span>
              <span className="stat-sub">Delivered cleanly</span>
            </div>
            <div className="stat-card">
              <span className="stat-label">Failed</span>
              <span className={`stat-value ${(status?.failed ?? 0) > 0 ? 'count-err' : ''}`}>
                {(status?.failed ?? 0).toLocaleString()}
              </span>
              <span className="stat-sub">Eligible for retry</span>
            </div>
            <div className="stat-card">
              <span className="stat-label">Oldest pending</span>
              <span className="stat-value">{formatAgeNs(status?.oldestAgeNs)}</span>
              <span className="stat-sub">Queue lag</span>
            </div>
          </div>

          <div className="toolbar">
            <div className="segmented" role="group" aria-label="Filter updates by status">
              {([
                ['', 'All'],
                ['pending', 'Pending'],
                ['processing', 'Processing'],
                ['done', 'Done'],
                ['failed', 'Failed'],
                ['discarded', 'Discarded'],
              ] as const).map(([val, label]) => (
                <button
                  key={label}
                  type="button"
                  className={updateFilter === val ? 'active' : ''}
                  onClick={() => setUpdateFilter(val)}
                >
                  {label}
                </button>
              ))}
            </div>

            <button
              type="button"
              className="secondary btn-sm"
              disabled={loadingQueue}
              onClick={() => void loadQueue(updateFilter)}
            >
              <RefreshCw size={13} className={loadingQueue ? 'spin' : ''} />
              <span>Refresh</span>
            </button>
          </div>

          {loadingQueue && updates.length === 0 ? (
            <div className="inline-loading">
              <Loader2 size={15} className="spin" />
              <span>Loading queue updates…</span>
            </div>
          ) : updates.length === 0 ? (
            <div className="empty-state">
              <div className="empty-icon"><Activity size={18} /></div>
              <h3>No updates{updateFilter ? ` with status "${updateFilter}"` : ''}</h3>
              <p>Incoming webhook deliveries for this bot will appear here with retry controls.</p>
            </div>
          ) : (
            <div className="table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>Update ID</th>
                    <th>Status</th>
                    <th className="num">Attempts</th>
                    <th>Created</th>
                    <th>Last error</th>
                    <th className="col-actions">Actions</th>
                  </tr>
                </thead>
                <tbody>
                  {updates.map((u) => {
                    const busy = actingUpdateId === u.updateId
                    const isFailed = u.status === 'failed'
                    return (
                      <tr key={u.id}>
                        <td className="mono">{u.updateId}</td>
                        <td><span className={`badge ${u.status}`}>{u.status}</span></td>
                        <td className="num">{u.attempts}</td>
                        <td title={u.createdAt}>{formatTimestamp(u.createdAt)}</td>
                        <td className="mono muted" style={{ maxWidth: '280px' }}>
                          <span className="truncate" style={{ display: 'block' }} title={u.lastError || ''}>
                            {u.lastError || '—'}
                          </span>
                        </td>
                        <td className="col-actions">
                          {u.status === 'discarded' ? (
                            <span className="muted" style={{ fontSize: '12px' }}>—</span>
                          ) : (
                            <div className="row" style={{ justifyContent: 'flex-end', flexWrap: 'nowrap' }}>
                              <button
                                type="button"
                                className="secondary btn-sm"
                                disabled={!isFailed || busy}
                                onClick={() => actOnUpdate(u.updateId, 'retry')}
                              >
                                {busy ? <Loader2 size={12} className="spin" /> : <RotateCw size={12} />}
                                <span>Retry</span>
                              </button>
                              <button
                                type="button"
                                className="btn-danger btn-sm"
                                disabled={!isFailed || busy}
                                onClick={() => setConfirmDiscard(u.updateId)}
                              >
                                <Trash2 size={12} />
                                <span>Discard</span>
                              </button>
                            </div>
                          )}
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
          )}
        </>
      )}

      {/* ==================== AUDIT LOG TAB ==================== */}
      {tab === 'audit' && (
        <>
          <div className="section-header">
            <div>
              <h2>Audit log</h2>
            </div>
            <button type="button" className="secondary btn-sm" disabled={loadingAudit} onClick={() => void loadAudit()}>
              <RefreshCw size={13} className={loadingAudit ? 'spin' : ''} />
              <span>Refresh</span>
            </button>
          </div>

          {auditUnavailable ? (
            <div className="banner info">
              <Info size={15} />
              <div className="banner-body">Audit log storage is not configured on this server.</div>
            </div>
          ) : loadingAudit && records.length === 0 ? (
            <div className="inline-loading">
              <Loader2 size={15} className="spin" />
              <span>Loading audit records…</span>
            </div>
          ) : records.length === 0 ? (
            <div className="empty-state">
              <div className="empty-icon"><ScrollText size={18} /></div>
              <h3>No audit records yet</h3>
              <p>Administrative actions, secret rotations, test sends, and queue operations will appear here.</p>
            </div>
          ) : (
            <>
              <div className="toolbar">
                <div className="row">
                  <div className="input-wrap has-leading" style={{ width: 'min(280px, 100%)' }}>
                    <span className="input-leading" aria-hidden="true"><Search size={14} /></span>
                    <input
                      type="search"
                      aria-label="Filter audit records"
                      placeholder="Filter by action or entity…"
                      value={auditQuery}
                      onChange={(e) => setAuditQuery(e.target.value)}
                    />
                  </div>
                  <div className="segmented" role="group" aria-label="Filter by HTTP status">
                    <button type="button" className={auditBand === 'all' ? 'active' : ''} onClick={() => setAuditBand('all')}>All</button>
                    <button type="button" className={auditBand === '2xx' ? 'active' : ''} onClick={() => setAuditBand('2xx')}>2xx</button>
                    <button type="button" className={auditBand === 'err' ? 'active' : ''} onClick={() => setAuditBand('err')}>4xx / 5xx</button>
                  </div>
                </div>
                <span className="muted" style={{ fontSize: '12.5px' }}>
                  {filteredAudit.length} of {records.length} events
                </span>
              </div>

              {filteredAudit.length === 0 ? (
                <div className="empty-state">
                  <div className="empty-icon"><Search size={18} /></div>
                  <h3>No matching audit records</h3>
                  <button
                    type="button"
                    className="secondary btn-sm"
                    onClick={() => { setAuditQuery(''); setAuditBand('all') }}
                  >
                    Clear filters
                  </button>
                </div>
              ) : (
                <div className="table-wrap">
                  <table>
                    <thead>
                      <tr>
                        <th>When</th>
                        <th>Action</th>
                        <th>Entity</th>
                        <th className="num">Status</th>
                      </tr>
                    </thead>
                    <tbody>
                      {filteredAudit.map((r) => (
                        <tr key={r.ID}>
                          <td title={r.Timestamp}>{formatTimestamp(r.Timestamp)}</td>
                          <td><code>{r.Action}</code></td>
                          <td><code>{r.Entity}</code></td>
                          <td className="num">
                            <span className={`badge ${httpStatusClass(r.Status)}`}>{r.Status}</span>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </>
          )}
        </>
      )}

      {/* ==================== MODALS ==================== */}
      {confirmRotate && (
        <div className="modal-backdrop" onClick={() => !rotating && setConfirmRotate(false)}>
          <div className="modal" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <h2>Rotate webhook secret?</h2>
              <button type="button" className="btn-ghost btn-icon btn-sm" disabled={rotating} onClick={() => setConfirmRotate(false)}>
                <X size={15} />
              </button>
            </div>
            <div className="modal-body">
              <div className="banner warning" style={{ marginBottom: 0 }}>
                <AlertTriangle size={15} />
                <div className="banner-body">
                  This immediately invalidates the current webhook secret for <strong>{bot.name}</strong>. Incoming webhooks will fail until you update your provider with the new secret.
                </div>
              </div>
            </div>
            <div className="modal-footer">
              <button type="button" className="secondary" disabled={rotating} onClick={() => setConfirmRotate(false)}>
                Cancel
              </button>
              <button type="button" className="primary" disabled={rotating} onClick={rotateSecret}>
                {rotating ? <Loader2 size={14} className="spin" /> : <KeyRound size={14} />}
                <span>{rotating ? 'Rotating…' : 'Rotate secret'}</span>
              </button>
            </div>
          </div>
        </div>
      )}

      {rotateResult && (
        <div className="modal-backdrop">
          <div className="modal">
            <div className="modal-header">
              <h2>New webhook secret</h2>
            </div>
            <div className="modal-body">
              <div className="banner warning" style={{ marginBottom: 0 }}>
                <AlertTriangle size={15} />
                <div className="banner-body">
                  Shown once and cannot be recovered. The previous secret is no longer valid.
                </div>
              </div>
              <div className="field">
                <span className="field-label">Secret token</span>
                <div className="secret-box">
                  <span>{rotateResult.secretToken}</span>
                  <button
                    type="button"
                    className="secondary btn-sm"
                    onClick={() => copyText('rot-secret', rotateResult.secretToken, 'New secret token')}
                  >
                    {copiedKey === 'rot-secret' ? <Check size={13} /> : <Copy size={13} />}
                    <span>{copiedKey === 'rot-secret' ? 'Copied' : 'Copy'}</span>
                  </button>
                </div>
              </div>
            </div>
            <div className="modal-footer">
              <button type="button" className="primary" onClick={() => setRotateResult(null)}>
                Done
              </button>
            </div>
          </div>
        </div>
      )}

      {confirmDelete && (
        <div className="modal-backdrop" onClick={() => !deleting && setConfirmDelete(false)}>
          <div className="modal" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <h2>Delete {bot.name}?</h2>
              <button type="button" className="btn-ghost btn-icon btn-sm" disabled={deleting} onClick={() => setConfirmDelete(false)}>
                <X size={15} />
              </button>
            </div>
            <div className="modal-body">
              <div className="banner error" style={{ marginBottom: 0 }}>
                <AlertTriangle size={15} />
                <div className="banner-body">
                  This permanently removes <strong>{bot.name}</strong>, its encrypted credentials, and all queued updates. This action cannot be undone.
                </div>
              </div>
            </div>
            <div className="modal-footer">
              <button type="button" className="secondary" disabled={deleting} onClick={() => setConfirmDelete(false)}>
                Cancel
              </button>
              <button type="button" className="btn-danger-solid" disabled={deleting} onClick={deleteBot}>
                {deleting ? <Loader2 size={14} className="spin" /> : <Trash2 size={14} />}
                <span>{deleting ? 'Deleting…' : 'Delete bot'}</span>
              </button>
            </div>
          </div>
        </div>
      )}

      {sendOpen && (
        <div className="modal-backdrop" onClick={() => !sending && setSendOpen(false)}>
          <form className="modal" onClick={(e) => e.stopPropagation()} onSubmit={sendTest}>
            <div className="modal-header">
              <h2>Send a test message</h2>
              <button type="button" className="btn-ghost btn-icon btn-sm" disabled={sending} onClick={() => setSendOpen(false)}>
                <X size={15} />
              </button>
            </div>
            <div className="modal-body">
              <div className="field">
                <label htmlFor="send-chat">Allowlisted chat ID</label>
                <input
                  id="send-chat"
                  placeholder="123456789"
                  value={chatID}
                  onChange={(e) => setChatID(e.target.value)}
                  required
                  autoFocus
                />
                <span className="field-help">
                  Must be included in the server&apos;s <code>Controller.SendAllowlist</code>.
                </span>
              </div>

              <Dropdown
                label="Parse mode"
                value={parseMode}
                onChange={setParseMode}
                options={[
                  { value: '', label: 'Plain text' },
                  { value: 'HTML', label: 'HTML' },
                  { value: 'MarkdownV2', label: 'MarkdownV2' },
                ]}
              />

              <div className="field">
                <label htmlFor="send-text">Message text</label>
                <textarea
                  id="send-text"
                  placeholder="Hello from go-bot!"
                  value={text}
                  onChange={(e) => setText(e.target.value)}
                  required
                />
              </div>
            </div>
            <div className="modal-footer">
              <button type="button" className="secondary" disabled={sending} onClick={() => setSendOpen(false)}>
                Cancel
              </button>
              <button type="submit" className="primary" disabled={sending || !chatID.trim() || !text.trim()}>
                {sending ? <Loader2 size={14} className="spin" /> : <Send size={14} />}
                <span>{sending ? 'Sending…' : 'Send message'}</span>
              </button>
            </div>
          </form>
        </div>
      )}

      {confirmDiscard && (
        <div
          className="modal-backdrop"
          onClick={() => actingUpdateId !== confirmDiscard && setConfirmDiscard(null)}
        >
          <div className="modal" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <h2>Discard failed update?</h2>
              <button
                type="button"
                className="btn-ghost btn-icon btn-sm"
                disabled={actingUpdateId === confirmDiscard}
                onClick={() => setConfirmDiscard(null)}
              >
                <X size={15} />
              </button>
            </div>
            <div className="modal-body">
              <div className="banner warning" style={{ marginBottom: 0 }}>
                <AlertTriangle size={15} />
                <div className="banner-body">
                  Update <code>{confirmDiscard}</code> will be marked as discarded and will no longer be retried.
                </div>
              </div>
            </div>
            <div className="modal-footer">
              <button
                type="button"
                className="secondary"
                disabled={actingUpdateId === confirmDiscard}
                onClick={() => setConfirmDiscard(null)}
              >
                Cancel
              </button>
              <button
                type="button"
                className="btn-danger-solid"
                disabled={actingUpdateId === confirmDiscard}
                onClick={async () => {
                  const target = confirmDiscard
                  await actOnUpdate(target, 'discard')
                  setConfirmDiscard(null)
                }}
              >
                {actingUpdateId === confirmDiscard ? <Loader2 size={14} className="spin" /> : <Trash2 size={14} />}
                <span>{actingUpdateId === confirmDiscard ? 'Discarding…' : 'Discard update'}</span>
              </button>
            </div>
          </div>
        </div>
      )}
    </section>
  )
}
