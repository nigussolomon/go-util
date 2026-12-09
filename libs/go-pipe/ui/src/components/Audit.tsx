import { Fragment, useCallback, useEffect, useMemo, useState } from 'react'
import { AlertCircle, ChevronDown, ChevronRight, Loader2, RefreshCw, ScrollText, Search } from 'lucide-react'
import { api, describeApiError, type AuditRecord } from '../api/client'
import { formatTimestamp } from '../utils/format'

interface Props {
  pipeId: string
}

type StatusBand = 'all' | '2xx' | 'err'

function statusClass(code: number): string {
  if (code >= 200 && code < 300) return 'http-ok'
  if (code >= 400 && code < 500) return 'http-warn'
  if (code >= 500) return 'http-err'
  return 'http-neutral'
}

export default function Audit({ pipeId }: Props) {
  const [records, setRecords] = useState<AuditRecord[]>([])
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)
  const [query, setQuery] = useState('')
  const [band, setBand] = useState<StatusBand>('all')
  const [expanded, setExpanded] = useState<string | null>(null)

  const load = useCallback(() => {
    setLoading(true)
    setError(null)
    api.readAudit(pipeId)
      .then((result) => setRecords(result.records))
      .catch((err: unknown) => setError(describeApiError(err)))
      .finally(() => setLoading(false))
  }, [pipeId])

  useEffect(() => { load() }, [load])

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    return records.filter((r) => {
      if (band === '2xx' && (r.Status < 200 || r.Status >= 300)) return false
      if (band === 'err' && r.Status < 400) return false
      if (!q) return true
      return (
        r.Action.toLowerCase().includes(q) ||
        r.Entity.toLowerCase().includes(q) ||
        String(r.Status).includes(q)
      )
    })
  }, [records, query, band])

  return (
    <section>
      <div className="section-header">
        <div>
          <h2>Audit log</h2>
        </div>
        <button type="button" className="secondary btn-sm" onClick={load} disabled={loading}>
          <RefreshCw size={13} className={loading ? 'spin' : ''} />
          <span>Refresh</span>
        </button>
      </div>
      <p className="card-desc">
        Action metadata only — no payload or field values are logged. Identifiers are hashed by default.
      </p>

      {loading && records.length === 0 ? (
        <div className="inline-loading">
          <Loader2 size={15} className="spin" />
          <span>Loading audit records…</span>
        </div>
      ) : error ? (
        <div className="error" role="alert">
          <AlertCircle size={15} />
          <div className="banner-body">{error}</div>
        </div>
      ) : records.length === 0 ? (
        <div className="empty-state">
          <div className="empty-icon">
            <ScrollText size={18} />
          </div>
          <h3>No audit records</h3>
          <p>Administrative actions and pipeline runs for this pipe will appear here.</p>
        </div>
      ) : (
        <>
          <div className="toolbar">
            <div className="row">
              <div className="input-wrap has-leading" style={{ width: 'min(280px, 100%)' }}>
                <span className="input-leading" aria-hidden="true">
                  <Search size={14} />
                </span>
                <input
                  type="search"
                  aria-label="Filter audit records"
                  placeholder="Filter by action or entity…"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                />
              </div>

              <div className="segmented" role="group" aria-label="Filter by HTTP status">
                <button type="button" className={band === 'all' ? 'active' : ''} onClick={() => setBand('all')}>
                  All
                </button>
                <button type="button" className={band === '2xx' ? 'active' : ''} onClick={() => setBand('2xx')}>
                  2xx
                </button>
                <button type="button" className={band === 'err' ? 'active' : ''} onClick={() => setBand('err')}>
                  4xx / 5xx
                </button>
              </div>
            </div>
            <span className="muted" style={{ fontSize: '12.5px' }}>
              {filtered.length} of {records.length} events
            </span>
          </div>

          {filtered.length === 0 ? (
            <div className="empty-state">
              <div className="empty-icon"><Search size={18} /></div>
              <h3>No matching audit records</h3>
              <p>Try clearing your filter criteria.</p>
              <button type="button" className="secondary btn-sm" onClick={() => { setQuery(''); setBand('all') }}>
                Clear filters
              </button>
            </div>
          ) : (
            <div className="table-wrap">
              <table>
                <thead>
                  <tr>
                    <th style={{ width: '28px' }} />
                    <th>When</th>
                    <th>Action</th>
                    <th>Entity</th>
                    <th className="num">Status</th>
                  </tr>
                </thead>
                <tbody>
                  {filtered.map((r) => {
                    const hasDetails = Boolean(r.Details && (r.Details.Before !== undefined || r.Details.After !== undefined))
                    const isOpen = expanded === r.ID
                    return (
                      <Fragment key={r.ID}>
                        <tr
                          className={hasDetails ? 'clickable' : ''}
                          onClick={() => hasDetails && setExpanded(isOpen ? null : r.ID)}
                        >
                          <td style={{ paddingRight: 0 }}>
                            {hasDetails && (
                              isOpen ? <ChevronDown size={14} className="muted" /> : <ChevronRight size={14} className="muted" />
                            )}
                          </td>
                          <td title={r.Timestamp}>{formatTimestamp(r.Timestamp)}</td>
                          <td><code>{r.Action}</code></td>
                          <td><code>{r.Entity}</code></td>
                          <td className="num">
                            <span className={`badge ${statusClass(r.Status)}`}>{r.Status}</span>
                          </td>
                        </tr>
                        {hasDetails && isOpen && (
                          <tr className="audit-detail-row">
                            <td colSpan={5}>
                              <pre className="audit-detail-pre">{JSON.stringify(r.Details, null, 2)}</pre>
                            </td>
                          </tr>
                        )}
                      </Fragment>
                    )
                  })}
                </tbody>
              </table>
            </div>
          )}
        </>
      )}
    </section>
  )
}
