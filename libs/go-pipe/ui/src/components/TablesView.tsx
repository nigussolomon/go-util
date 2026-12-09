import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  AlertCircle, ChevronDown, ChevronLeft, ChevronRight, ChevronUp, Copy,
  Database, Loader2, RefreshCw, Search, Terminal, X,
} from 'lucide-react'
import {
  api, describeApiError, type ColumnInfo, type Pipe, type QueryResult, type TableInfo,
} from '../api/client'
import Dropdown from './Dropdown'
import { useToast } from './Toast'

interface Props {
  onQueryTable: (table: string) => void
  pipeId?: string
}

function formatCell(v: any): string {
  if (v === null || v === undefined) return '—'
  if (typeof v === 'object') return JSON.stringify(v)
  return String(v)
}

function formatCellPretty(v: any): string {
  if (v === null || v === undefined) return 'NULL'
  if (typeof v === 'object') return JSON.stringify(v, null, 2)
  return String(v)
}

export default function TablesView({ onQueryTable, pipeId }: Props) {
  const { notify } = useToast()
  const [tables, setTables] = useState<TableInfo[]>([])
  const [tableFilter, setTableFilter] = useState('')
  const [selected, setSelected] = useState('')
  const [columns, setColumns] = useState<ColumnInfo[]>([])
  const [showSchema, setShowSchema] = useState(true)
  const [result, setResult] = useState<QueryResult | null>(null)
  const [limit, setLimit] = useState(100)
  const [offset, setOffset] = useState(0)
  const [orderBy, setOrderBy] = useState('')
  const [order, setOrder] = useState('ASC')
  const [loading, setLoading] = useState(true)
  const [loadingRows, setLoadingRows] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [inspected, setInspected] = useState<{ col: string; value: any } | null>(null)
  const [pipes, setPipes] = useState<Pipe[]>([])
  const [scope, setScope] = useState(pipeId || '')
  const [loadedScope, setLoadedScope] = useState('')

  useEffect(() => { setScope(pipeId || '') }, [pipeId])
  useEffect(() => {
    // A table from the previous namespace does not exist in the new one.
    setSelected('')
    setColumns([])
    setResult(null)
  }, [scope])
  useEffect(() => {
    api.listPipes().then((res) => setPipes(res.pipes)).catch(() => {})
  }, [])

  const loadTables = useCallback(() => {
    setLoading(true)
    setError(null)
    api.listTables(scope)
      .then((res) => {
        setTables(res.tables)
        setSelected((prev) => (prev && res.tables.some((t) => t.name === prev) ? prev : res.tables[0]?.name ?? ''))
      })
      .catch((e: unknown) => setError(describeApiError(e)))
      .finally(() => { setLoadedScope(scope); setLoading(false) })
  }, [scope])

  useEffect(() => { loadTables() }, [loadTables])

  useEffect(() => {
    if (!selected || loadedScope !== scope) { setColumns([]); setResult(null); return }
    let active = true
    setLoadingRows(true)
    setError(null)
    setInspected(null)
    Promise.all([
      api.tableSchema(selected, scope).then((res) => { if (active) setColumns(res.columns || []) }),
      api.tableRows(selected, limit, offset, orderBy, order, scope).then((res) => { if (active) setResult(res || null) }),
    ])
      .catch((e: unknown) => { if (active) setError(describeApiError(e)) })
      .finally(() => { if (active) setLoadingRows(false) })
    return () => { active = false }
  }, [selected, limit, offset, orderBy, order, scope, loadedScope])

  const filteredTables = useMemo(() => {
    const q = tableFilter.trim().toLowerCase()
    if (!q) return tables
    return tables.filter((t) => t.name.toLowerCase().includes(q))
  }, [tables, tableFilter])

  function sort(col: string) {
    if (orderBy === col) setOrder((o) => (o === 'ASC' ? 'DESC' : 'ASC'))
    else { setOrderBy(col); setOrder('ASC') }
    setOffset(0)
  }

  async function copyValue(val: any) {
    try {
      await navigator.clipboard.writeText(formatCellPretty(val))
      notify('Cell value copied', 'success')
    } catch {
      notify('Clipboard unavailable', 'error')
    }
  }

  const startRow = result && result.rowCount > 0 ? offset + 1 : 0
  const endRow = result ? offset + result.rowCount : 0

  return (
    <section>
      <div className="page-header">
        <div className="page-title-block">
          <div className="page-title-group">
            <h1 className="page-title">Tables</h1>
            {tables.length > 0 && <span className="version-pill">{tables.length}</span>}
          </div>
          <p className="page-subtitle">Read-only explorer for the disposable landing database.</p>
        </div>
        <div className="row">
          <Dropdown
            ariaLabel="Table namespace"
            value={scope}
            options={[
              { value: '', label: 'Shared data plane' },
              ...pipes.map((p) => ({ value: p.ID, label: p.Name })),
            ]}
            onChange={setScope}
            className="namespace-select"
          />
          <button type="button" className="secondary" onClick={loadTables} disabled={loading}>
            <RefreshCw size={14} className={loading ? 'spin' : ''} />
            <span>Refresh</span>
          </button>
        </div>
      </div>

      {error && (
        <div className="banner error" role="alert">
          <AlertCircle size={15} />
          <div className="banner-body">{error}</div>
          <button type="button" className="btn-ghost btn-icon btn-sm" aria-label="Dismiss" onClick={() => setError(null)}>
            <X size={13} />
          </button>
        </div>
      )}

      {loading && tables.length === 0 ? (
        <div className="inline-loading">
          <Loader2 size={15} className="spin" />
          <span>Loading tables…</span>
        </div>
      ) : tables.length === 0 ? (
        <div className="empty-state">
          <div className="empty-icon"><Database size={19} /></div>
          <h3>No landing tables yet</h3>
          <p>Run a registered pipe to materialize tables in the landing database.</p>
        </div>
      ) : (
        <div className="data-layout">
          <aside className="data-tables">
            <div className="data-tables-title">
              <span className="row" style={{ gap: '6px' }}><Database size={12} /> Tables</span>
              <span>{tables.length}</span>
            </div>
            {tables.length > 4 && (
              <div className="data-tables-search">
                <div className="input-wrap has-leading">
                  <span className="input-leading" aria-hidden="true"><Search size={12} /></span>
                  <input
                    type="search"
                    aria-label="Filter tables"
                    placeholder="Filter tables…"
                    value={tableFilter}
                    onChange={(e) => setTableFilter(e.target.value)}
                  />
                </div>
              </div>
            )}
            <div className="data-tables-list">
              {filteredTables.length === 0 ? (
                <div className="sidebar-empty-hint">No tables match “{tableFilter.trim()}”</div>
              ) : (
                filteredTables.map((t) => (
                  <button
                    key={t.name}
                    type="button"
                    className={selected === t.name ? 'active' : ''}
                    onClick={() => {
                      setSelected(t.name)
                      setOffset(0)
                      setOrderBy('')
                      setOrder('ASC')
                    }}
                    title={t.name}
                  >
                    <span className="truncate">{t.name}</span>
                    <small>{t.estimatedRows.toLocaleString()}</small>
                  </button>
                ))
              )}
            </div>
          </aside>

          <div className="data-main">
            <div className="data-main-head">
              <div className="row">
                <strong className="mono" style={{ fontSize: '15px' }}>{selected}</strong>
                {columns.length > 0 && (
                  <button
                    type="button"
                    className="btn-ghost btn-sm"
                    onClick={() => setShowSchema((s) => !s)}
                  >
                    {showSchema ? <ChevronUp size={13} /> : <ChevronDown size={13} />}
                    <span>Schema ({columns.length})</span>
                  </button>
                )}
              </div>
              <button type="button" className="secondary btn-sm" onClick={() => onQueryTable(selected)}>
                <Terminal size={13} />
                <span>Open in SQL console</span>
              </button>
            </div>

            {showSchema && columns.length > 0 && (
              <div className="data-columns">
                {columns.map((c) => (
                  <span key={c.name} className={c.primaryKey ? 'pk' : ''}>
                    <code>{c.name}</code>
                    {c.type.toLowerCase()}
                    {!c.nullable ? ' · not null' : ''}
                    {c.primaryKey ? ' · PK' : ''}
                  </span>
                ))}
              </div>
            )}

            {result ? (
              <>
                <div className="data-table-wrap">
                  {loadingRows && (
                    <div className="table-loading-overlay">
                      <Loader2 size={20} className="spin" />
                    </div>
                  )}
                  <table className="data-table">
                    <thead>
                      <tr>
                        {result.columns.map((c) => (
                          <th key={c}>
                            <button type="button" className="sort-btn" onClick={() => sort(c)}>
                              {c}{orderBy === c ? (order === 'ASC' ? ' ↑' : ' ↓') : ''}
                            </button>
                          </th>
                        ))}
                      </tr>
                    </thead>
                    <tbody>
                      {result.rows.length === 0 ? (
                        <tr>
                          <td colSpan={Math.max(1, result.columns.length)} className="muted" style={{ textAlign: 'center', padding: '24px' }}>
                            This table has no rows.
                          </td>
                        </tr>
                      ) : (
                        result.rows.map((row, i) => (
                          <tr key={i}>
                            {row.map((v, j) => (
                              <td
                                key={j}
                                className="mono cell-clickable"
                                title="Click to inspect full value"
                                onClick={() => setInspected({ col: result.columns[j] ?? `col_${j}`, value: v })}
                              >
                                {formatCell(v)}
                              </td>
                            ))}
                          </tr>
                        ))
                      )}
                    </tbody>
                  </table>
                </div>

                {inspected && (
                  <div className="cell-inspector">
                    <div className="cell-inspector-head">
                      <span>Inspecting column <code>{inspected.col}</code></span>
                      <div className="row">
                        <button type="button" className="secondary btn-sm" onClick={() => copyValue(inspected.value)}>
                          <Copy size={12} /><span>Copy</span>
                        </button>
                        <button type="button" className="btn-ghost btn-icon btn-sm" aria-label="Close inspector" onClick={() => setInspected(null)}>
                          <X size={13} />
                        </button>
                      </div>
                    </div>
                    <pre>{formatCellPretty(inspected.value)}</pre>
                  </div>
                )}

                <div className="data-pager">
                  <span>
                    {result.rowCount > 0 ? `Rows ${startRow}–${endRow}` : '0 rows'}
                    {result.truncated ? ' (truncated)' : ''} · {result.duration}
                  </span>
                  <div className="row">
                    <span className="muted">Per page:</span>
                    <Dropdown
                      ariaLabel="Rows per page"
                      className="dd-limit"
                      value={String(limit)}
                      options={[25, 100, 500, 1000].map((n) => ({ value: String(n), label: String(n) }))}
                      onChange={(v) => { setLimit(Number(v)); setOffset(0) }}
                    />
                    <button
                      type="button"
                      className="secondary btn-icon btn-sm"
                      aria-label="Previous page"
                      disabled={offset === 0}
                      onClick={() => setOffset((o) => Math.max(0, o - limit))}
                    >
                      <ChevronLeft size={14} />
                    </button>
                    <button
                      type="button"
                      className="secondary btn-icon btn-sm"
                      aria-label="Next page"
                      disabled={result.rowCount < limit}
                      onClick={() => setOffset((o) => o + limit)}
                    >
                      <ChevronRight size={14} />
                    </button>
                  </div>
                </div>
              </>
            ) : loadingRows ? (
              <div className="inline-loading">
                <Loader2 size={15} className="spin" />
                <span>Loading rows…</span>
              </div>
            ) : null}
          </div>
        </div>
      )}
    </section>
  )
}
