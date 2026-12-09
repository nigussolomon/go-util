import { useMemo, useState } from 'react'
import { ChevronRight, Layers, Plus, RefreshCw, Search } from 'lucide-react'
import { type Pipe } from '../api/client'

interface Props {
  pipes: Pipe[]
  refreshing: boolean
  onRefresh: () => void
  onSelect: (id: string) => void
  onNew: () => void
}

type StatusFilter = 'all' | 'enabled' | 'disabled'

export default function Pipes({ pipes, refreshing, onRefresh, onSelect, onNew }: Props) {
  const [query, setQuery] = useState('')
  const [statusFilter, setStatusFilter] = useState<StatusFilter>('all')

  const counts = useMemo(() => {
    let enabled = 0
    let disabled = 0
    for (const p of pipes) {
      if (p.Status === 'enabled') enabled++
      else disabled++
    }
    return { total: pipes.length, enabled, disabled }
  }, [pipes])

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    return pipes.filter((p) => {
      if (statusFilter !== 'all' && p.Status !== statusFilter) return false
      if (!q) return true
      return (
        p.Name.toLowerCase().includes(q) ||
        p.ID.toLowerCase().includes(q) ||
        p.Status.toLowerCase().includes(q)
      )
    })
  }, [pipes, query, statusFilter])

  return (
    <section>
      <div className="page-header">
        <div className="page-title-block">
          <div className="page-title-group">
            <h1 className="page-title">Pipes</h1>
            {pipes.length > 0 && <span className="version-pill">{pipes.length}</span>}
          </div>
          <p className="page-subtitle">Read-only ingestion pipelines registered on this engine.</p>
        </div>
        <div className="row">
          <button type="button" className="secondary" onClick={onRefresh} disabled={refreshing}>
            <RefreshCw size={14} className={refreshing ? 'spin' : ''} />
            <span>Refresh</span>
          </button>
          <button type="button" className="primary" onClick={onNew}>
            <Plus size={14} />
            <span>New pipe</span>
          </button>
        </div>
      </div>

      {pipes.length === 0 ? (
        <div className="empty-state">
          <div className="empty-icon">
            <Layers size={19} />
          </div>
          <h3>No pipes registered yet</h3>
          <p>Create a pipe definition with the guided wizard or upload YAML/JSON to start syncing read-only data.</p>
          <button type="button" className="primary" onClick={onNew}>
            <Plus size={14} />
            <span>Create first pipe</span>
          </button>
        </div>
      ) : (
        <>
          <div className="stat-grid">
            <div className="stat-card">
              <span className="stat-label">Total pipes</span>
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
                  aria-label="Filter pipes"
                  placeholder="Search by name or ID…"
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
                Showing {filtered.length} of {pipes.length}
              </span>
            )}
          </div>

          {filtered.length === 0 ? (
            <div className="empty-state">
              <div className="empty-icon">
                <Search size={18} />
              </div>
              <h3>No matching pipes</h3>
              <p>No pipes match the current filter criteria.</p>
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
                    <th>Pipe</th>
                    <th>Version</th>
                    <th>Status</th>
                    <th className="col-actions" />
                  </tr>
                </thead>
                <tbody>
                  {filtered.map((pipe) => (
                    <tr
                      key={pipe.ID}
                      className="clickable"
                      onClick={() => onSelect(pipe.ID)}
                    >
                      <td>
                        <div style={{ display: 'flex', flexDirection: 'column', gap: '2px' }}>
                          <button
                            type="button"
                            className="link"
                            style={{ alignSelf: 'flex-start' }}
                            onClick={(e) => {
                              e.stopPropagation()
                              onSelect(pipe.ID)
                            }}
                          >
                            {pipe.Name}
                          </button>
                          <span className="mono muted" style={{ fontSize: '11.5px' }}>{pipe.ID}</span>
                        </div>
                      </td>
                      <td className="mono">v{pipe.Version}</td>
                      <td>
                        <span className={`badge ${pipe.Status}`}>
                          <span className={`dot ${pipe.Status}`} aria-hidden="true" />
                          {pipe.Status}
                        </span>
                      </td>
                      <td className="col-actions">
                        <ChevronRight size={15} className="muted" />
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </>
      )}
    </section>
  )
}
