import { useCallback, useEffect, useMemo, useState, type FormEvent } from 'react'
import {
  AlertTriangle, Bot as BotIcon, Check, ChevronRight, Copy, Eye, EyeOff,
  Loader2, Plus, Power, PowerOff, RefreshCw, Search, Trash2, X,
} from 'lucide-react'
import { api, describeApiError, type Bot, type Provisioning } from '../api/client'
import Dropdown from './Dropdown'
import { useToast } from './Toast'

type StatusFilter = 'all' | 'enabled' | 'disabled'

interface Props {
  bots: Bot[]
  loading: boolean
  refreshing: boolean
  openCreateSignal: number
  onRefresh: () => void
  onSelect: (id: string) => void
  onBotChanged: (bot: Bot) => void
  onBotDeleted: (id: string) => void
}

export default function Bots({
  bots, loading, refreshing, openCreateSignal,
  onRefresh, onSelect, onBotChanged, onBotDeleted,
}: Props) {
  const { notify } = useToast()
  const [query, setQuery] = useState('')
  const [statusFilter, setStatusFilter] = useState<StatusFilter>('all')

  const [creating, setCreating] = useState(false)
  const [name, setName] = useState('')
  const [channel, setChannel] = useState('telegram')
  const [token, setToken] = useState('')
  const [showToken, setShowToken] = useState(false)
  const [metadata, setMetadata] = useState('')
  const [metaError, setMetaError] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)

  const [provisioning, setProvisioning] = useState<Provisioning | null>(null)
  const [copiedField, setCopiedField] = useState<string | null>(null)

  const [togglingId, setTogglingId] = useState<string | null>(null)
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null)
  const [deletingId, setDeletingId] = useState<string | null>(null)

  const closeCreateModal = useCallback(() => {
    setCreating(false)
    setName('')
    setChannel('telegram')
    setToken('')
    setShowToken(false)
    setMetadata('')
    setMetaError(null)
  }, [])

  useEffect(() => {
    if (openCreateSignal > 0) setCreating(true)
  }, [openCreateSignal])

  useEffect(() => {
    if (!creating) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !submitting) closeCreateModal()
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [creating, submitting, closeCreateModal])

  const counts = useMemo(() => {
    let enabled = 0
    let disabled = 0
    for (const b of bots) {
      if (b.enabled) enabled++
      else disabled++
    }
    return { total: bots.length, enabled, disabled }
  }, [bots])

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    return bots.filter((b) => {
      if (statusFilter === 'enabled' && !b.enabled) return false
      if (statusFilter === 'disabled' && b.enabled) return false
      if (!q) return true
      return (
        b.name.toLowerCase().includes(q) ||
        b.slug.toLowerCase().includes(q) ||
        b.channel.toLowerCase().includes(q) ||
        b.id.toLowerCase().includes(q)
      )
    })
  }, [bots, query, statusFilter])

  async function copyText(key: string, value: string, label: string) {
    try {
      await navigator.clipboard.writeText(value)
      setCopiedField(key)
      notify(`${label} copied`, 'success')
      window.setTimeout(() => setCopiedField((prev) => (prev === key ? null : prev)), 1600)
    } catch {
      notify('Clipboard unavailable', 'error')
    }
  }

  async function create(event: FormEvent) {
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
    }
    setSubmitting(true)
    try {
      const result = await api.createBot({
        name: name.trim(),
        channel,
        token: token.trim(),
        ...(parsedMeta !== undefined ? { metadata: parsedMeta } : {}),
      })
      setProvisioning(result)
      closeCreateModal()
      onRefresh()
      notify(`Created bot "${result.name}"`, 'success')
    } catch (err) {
      notify(describeApiError(err), 'error')
    } finally {
      setSubmitting(false)
    }
  }

  async function toggle(bot: Bot) {
    setTogglingId(bot.id)
    try {
      const updated = await api.updateBot(bot.id, { enabled: !bot.enabled })
      onBotChanged(updated)
      notify(updated.enabled ? `Enabled ${updated.name}` : `Disabled ${updated.name}`, 'info')
    } catch (err) {
      notify(describeApiError(err), 'error')
    } finally {
      setTogglingId(null)
    }
  }

  async function remove(bot: Bot) {
    setDeletingId(bot.id)
    try {
      await api.deleteBot(bot.id)
      setConfirmDeleteId(null)
      onBotDeleted(bot.id)
      notify(`Deleted ${bot.name}`, 'info')
    } catch (err) {
      notify(describeApiError(err), 'error')
    } finally {
      setDeletingId(null)
    }
  }

  return (
    <section>
      <div className="page-header">
        <div className="page-title-block">
          <div className="page-title-group">
            <h1 className="page-title">Bots</h1>
            {bots.length > 0 && <span className="version-pill">{bots.length}</span>}
          </div>
          <p className="page-subtitle">Manage registered bot endpoints, webhook routing, and delivery queues.</p>
        </div>
        <div className="row">
          <button type="button" className="secondary" onClick={onRefresh} disabled={refreshing}>
            <RefreshCw size={14} className={refreshing ? 'spin' : ''} />
            <span>Refresh</span>
          </button>
          <button type="button" className="primary" onClick={() => setCreating(true)}>
            <Plus size={14} />
            <span>New bot</span>
          </button>
        </div>
      </div>

      {loading && bots.length === 0 ? (
        <div className="inline-loading">
          <Loader2 size={16} className="spin" />
          <span>Loading bots…</span>
        </div>
      ) : bots.length === 0 ? (
        <div className="empty-state">
          <div className="empty-icon">
            <BotIcon size={19} />
          </div>
          <h3>No bots registered yet</h3>
          <p>Register a bot to provision a dedicated webhook path, secret token, and durable update queue.</p>
          <button type="button" className="primary" onClick={() => setCreating(true)}>
            <Plus size={14} />
            <span>Create first bot</span>
          </button>
        </div>
      ) : (
        <>
          <div className="stat-grid">
            <div className="stat-card">
              <span className="stat-label">Total bots</span>
              <span className="stat-value">{counts.total}</span>
            </div>
            <div className="stat-card">
              <span className="stat-label">
                <span>Enabled</span>
                <span className="dot enabled" aria-hidden="true" />
              </span>
              <span className="stat-value">{counts.enabled}</span>
            </div>
            <div className="stat-card">
              <span className="stat-label">
                <span>Disabled</span>
                <span className="dot disabled" aria-hidden="true" />
              </span>
              <span className="stat-value">{counts.disabled}</span>
            </div>
          </div>

          <div className="toolbar">
            <div className="row">
              <div className="input-wrap has-leading" style={{ width: 'min(300px, 100%)' }}>
                <span className="input-leading" aria-hidden="true">
                  <Search size={14} />
                </span>
                <input
                  type="search"
                  aria-label="Filter bots"
                  placeholder="Search by name, slug, or ID…"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                />
              </div>

              <div className="segmented" role="group" aria-label="Filter by status">
                <button
                  type="button"
                  className={statusFilter === 'all' ? 'active' : ''}
                  onClick={() => setStatusFilter('all')}
                >
                  All ({counts.total})
                </button>
                <button
                  type="button"
                  className={statusFilter === 'enabled' ? 'active' : ''}
                  onClick={() => setStatusFilter('enabled')}
                >
                  Enabled ({counts.enabled})
                </button>
                <button
                  type="button"
                  className={statusFilter === 'disabled' ? 'active' : ''}
                  onClick={() => setStatusFilter('disabled')}
                >
                  Disabled ({counts.disabled})
                </button>
              </div>
            </div>

            {(query.trim() || statusFilter !== 'all') && (
              <span className="muted" style={{ fontSize: '12.5px' }}>
                Showing {filtered.length} of {bots.length}
              </span>
            )}
          </div>

          {filtered.length === 0 ? (
            <div className="empty-state">
              <div className="empty-icon"><Search size={18} /></div>
              <h3>No matching bots</h3>
              <p>No bots match the current search or status filter.</p>
              <button
                type="button"
                className="secondary btn-sm"
                onClick={() => { setQuery(''); setStatusFilter('all') }}
              >
                Clear filters
              </button>
            </div>
          ) : (
            <div className="table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>Bot</th>
                    <th>Channel</th>
                    <th>Slug</th>
                    <th>Status</th>
                    <th className="col-actions">Actions</th>
                  </tr>
                </thead>
                <tbody>
                  {filtered.map((bot) => (
                    <tr
                      key={bot.id}
                      className="clickable"
                      onClick={() => onSelect(bot.id)}
                    >
                      <td>
                        <div style={{ display: 'flex', flexDirection: 'column', gap: '2px' }}>
                          <button
                            type="button"
                            className="link"
                            style={{ alignSelf: 'flex-start' }}
                            onClick={(e) => {
                              e.stopPropagation()
                              onSelect(bot.id)
                            }}
                          >
                            {bot.name}
                          </button>
                          <span className="mono muted" style={{ fontSize: '11.5px' }}>{bot.id}</span>
                        </div>
                      </td>
                      <td>
                        <span className="badge orange">{bot.channel}</span>
                      </td>
                      <td>
                        <span className="row" style={{ gap: '4px', flexWrap: 'nowrap' }}>
                          <code>{bot.slug}</code>
                          <button
                            type="button"
                            className="btn-ghost btn-icon btn-sm"
                            title="Copy slug"
                            aria-label={`Copy slug ${bot.slug}`}
                            onClick={(e) => {
                              e.stopPropagation()
                              copyText(`slug-${bot.id}`, bot.slug, 'Slug')
                            }}
                          >
                            {copiedField === `slug-${bot.id}` ? <Check size={12} /> : <Copy size={12} />}
                          </button>
                        </span>
                      </td>
                      <td>
                        <span className={`badge ${bot.enabled ? 'enabled' : 'disabled'}`}>
                          <span className={`dot ${bot.enabled ? 'enabled' : 'disabled'}`} aria-hidden="true" />
                          {bot.enabled ? 'enabled' : 'disabled'}
                        </span>
                      </td>
                      <td className="col-actions" onClick={(e) => e.stopPropagation()}>
                        {confirmDeleteId === bot.id ? (
                          <div className="row" style={{ justifyContent: 'flex-end', flexWrap: 'nowrap' }}>
                            <button
                              type="button"
                              className="btn-danger-solid btn-sm"
                              disabled={deletingId === bot.id}
                              onClick={() => remove(bot)}
                            >
                              {deletingId === bot.id && <Loader2 size={12} className="spin" />}
                              <span>Confirm</span>
                            </button>
                            <button
                              type="button"
                              className="btn-ghost btn-sm"
                              disabled={deletingId === bot.id}
                              onClick={() => setConfirmDeleteId(null)}
                            >
                              Cancel
                            </button>
                          </div>
                        ) : (
                          <div className="row" style={{ justifyContent: 'flex-end', flexWrap: 'nowrap' }}>
                            <button
                              type="button"
                              className="secondary btn-sm"
                              disabled={togglingId === bot.id}
                              title={bot.enabled ? 'Disable bot' : 'Enable bot'}
                              onClick={() => toggle(bot)}
                            >
                              {togglingId === bot.id ? (
                                <Loader2 size={13} className="spin" />
                              ) : bot.enabled ? (
                                <PowerOff size={13} />
                              ) : (
                                <Power size={13} />
                              )}
                              <span>{bot.enabled ? 'Disable' : 'Enable'}</span>
                            </button>
                            <button
                              type="button"
                              className="btn-danger btn-icon btn-sm"
                              title="Delete bot"
                              aria-label={`Delete ${bot.name}`}
                              onClick={() => setConfirmDeleteId(bot.id)}
                            >
                              <Trash2 size={13} />
                            </button>
                            <ChevronRight size={15} className="muted" />
                          </div>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </>
      )}

      {creating && (
        <div className="modal-backdrop" onClick={() => !submitting && closeCreateModal()}>
          <form className="modal" onClick={(e) => e.stopPropagation()} onSubmit={create}>
            <div className="modal-header">
              <h2>Register a new bot</h2>
              <button
                type="button"
                className="btn-ghost btn-icon btn-sm"
                aria-label="Close modal"
                disabled={submitting}
                onClick={closeCreateModal}
              >
                <X size={15} />
              </button>
            </div>
            <div className="modal-body">
              <div className="field">
                <label htmlFor="bot-name">Name</label>
                <input
                  id="bot-name"
                  placeholder="support-alerts-bot"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  required
                  autoFocus
                />
              </div>

              <Dropdown
                label="Channel"
                value={channel}
                onChange={setChannel}
                options={[{ value: 'telegram', label: 'Telegram' }]}
              />

              <div className="field">
                <label htmlFor="bot-token">Bot token</label>
                <div className="input-wrap has-trailing">
                  <input
                    id="bot-token"
                    type={showToken ? 'text' : 'password'}
                    placeholder="123456789:AAH..."
                    autoComplete="new-password"
                    value={token}
                    onChange={(e) => setToken(e.target.value)}
                    required
                  />
                  <div className="input-trailing">
                    <button
                      type="button"
                      className="btn-ghost btn-icon btn-sm"
                      aria-label={showToken ? 'Hide token' : 'Show token'}
                      onClick={() => setShowToken((v) => !v)}
                    >
                      {showToken ? <EyeOff size={14} /> : <Eye size={14} />}
                    </button>
                  </div>
                </div>
                <span className="field-help">
                  Encrypted at rest and never displayed again after registration.
                </span>
              </div>

              <div className="field">
                <label htmlFor="bot-meta">Metadata JSON (optional)</label>
                <textarea
                  id="bot-meta"
                  className="mono-input"
                  placeholder='{"team": "ops"}'
                  style={{ minHeight: '78px' }}
                  value={metadata}
                  onChange={(e) => { setMetadata(e.target.value); setMetaError(null) }}
                />
                {metaError && <span className="field-error">{metaError}</span>}
              </div>
            </div>
            <div className="modal-footer">
              <button type="button" className="secondary" disabled={submitting} onClick={closeCreateModal}>
                Cancel
              </button>
              <button type="submit" className="primary" disabled={submitting || !name.trim() || !token.trim()}>
                {submitting && <Loader2 size={14} className="spin" />}
                <span>{submitting ? 'Creating…' : 'Create bot'}</span>
              </button>
            </div>
          </form>
        </div>
      )}

      {provisioning && (
        <div className="modal-backdrop">
          <div className="modal" role="dialog" aria-modal="true" aria-labelledby="prov-title">
            <div className="modal-header">
              <h2 id="prov-title">Save webhook credentials</h2>
            </div>
            <div className="modal-body">
              <div className="banner warning" style={{ marginBottom: 0 }}>
                <AlertTriangle size={15} />
                <div className="banner-body">
                  The webhook secret token is shown <strong>once</strong> and cannot be recovered later. Configure your channel webhook before closing.
                </div>
              </div>

              <div className="field">
                <span className="field-label">Webhook URL</span>
                <div className="secret-box">
                  <span>{provisioning.webhookUrl || provisioning.webhookPath}</span>
                  <button
                    type="button"
                    className="secondary btn-sm"
                    onClick={() =>
                      copyText('prov-url', provisioning.webhookUrl || provisioning.webhookPath, 'Webhook URL')
                    }
                  >
                    {copiedField === 'prov-url' ? <Check size={13} /> : <Copy size={13} />}
                    <span>{copiedField === 'prov-url' ? 'Copied' : 'Copy'}</span>
                  </button>
                </div>
              </div>

              <div className="field">
                <span className="field-label">Secret token</span>
                <div className="secret-box">
                  <span>{provisioning.secretToken}</span>
                  <button
                    type="button"
                    className="secondary btn-sm"
                    onClick={() => copyText('prov-secret', provisioning.secretToken, 'Secret token')}
                  >
                    {copiedField === 'prov-secret' ? <Check size={13} /> : <Copy size={13} />}
                    <span>{copiedField === 'prov-secret' ? 'Copied' : 'Copy'}</span>
                  </button>
                </div>
              </div>
            </div>
            <div className="modal-footer">
              <button
                type="button"
                className="secondary"
                onClick={() => {
                  const id = provisioning.id
                  setProvisioning(null)
                  onSelect(id)
                }}
              >
                Open bot
              </button>
              <button type="button" className="primary" onClick={() => setProvisioning(null)}>
                Done
              </button>
            </div>
          </div>
        </div>
      )}
    </section>
  )
}
