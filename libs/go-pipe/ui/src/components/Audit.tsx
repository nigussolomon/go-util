import { useCallback, useEffect, useState } from 'react'
import { AlertCircle, Loader2, RefreshCw, ScrollText } from 'lucide-react'
import { api, describeApiError, type AuditRecord } from '../api/client'
import { formatTimestamp } from '../utils/format'

interface Props {
  pipeId: string
}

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

  const load = useCallback(() => {
    setLoading(true)
    setError(null)
    api.readAudit(pipeId)
      .then((result) => setRecords(result.records))
      .catch((err: unknown) => setError(describeApiError(err)))
      .finally(() => setLoading(false))
  }, [pipeId])

  useEffect(() => { load() }, [load])

  return (
    <section>
      <div className="section-header">
        <h2>Audit</h2>
        <button type="button" className="secondary btn-sm" onClick={load} disabled={loading}>
          <RefreshCw size={13} className={loading ? 'spin' : ''} />
          <span>Refresh</span>
        </button>
      </div>
      <p>Action metadata only — no payload or field values. Identifiers are hashed by default.</p>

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
          <p className="muted">Administrative actions and runs for this pipe will appear here.</p>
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
              {records.map((r) => (
                <tr key={r.ID}>
                  <td title={r.Timestamp}>{formatTimestamp(r.Timestamp)}</td>
                  <td><code>{r.Action}</code></td>
                  <td><code>{r.Entity}</code></td>
                  <td className="num">
                    <span className={`badge ${statusClass(r.Status)}`}>{r.Status}</span>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
}
