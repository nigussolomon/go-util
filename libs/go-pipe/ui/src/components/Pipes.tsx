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

export default function Pipes({ pipes, refreshing, onRefresh, onSelect, onNew }: Props) {
  const [query, setQuery] = useState('')

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return pipes
    return pipes.filter(
      (p) => p.Name.toLowerCase().includes(q) || p.Status.toLowerCase().includes(q),
    )
  }, [pipes, query])

  return (
    <section>
      <div className="page-header">
        <div className="page-title-group">
          <h1 className="page-title">Pipes</h1>
          {pipes.length > 0 && <span className="version-pill">{pipes.length}</span>}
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
            <Layers size={18} />
          </div>
          <h3>No pipes registered yet</h3>
          <p className="muted">Upload a YAML or JSON pipe definition to start syncing read-only data.</p>
          <button type="button" className="primary" onClick={onNew}>
            <Plus size={14} />
            <span>New pipe</span>
          </button>
        </div>
      ) : (
        <>
          <div className="toolbar">
            <div className="input-wrap has-leading" style={{ width: 'min(280px, 100%)' }}>
              <span className="input-leading" aria-hidden="true">
                <Search size={14} />
              </span>
              <input
                type="search"
                aria-label="Filter pipes"
                placeholder="Filter pipes by name or status…"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
              />
            </div>
            {query.trim() && (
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
              <p className="muted">No pipes match “{query.trim()}”.</p>
              <button type="button" className="secondary btn-sm" onClick={() => setQuery('')}>
                Clear filter
              </button>
            </div>
          ) : (
            <div className="table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>Name</th>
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
                        <button
                          type="button"
                          className="link"
                          onClick={(e) => {
                            e.stopPropagation()
                            onSelect(pipe.ID)
                          }}
                        >
                          {pipe.Name}
                        </button>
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
