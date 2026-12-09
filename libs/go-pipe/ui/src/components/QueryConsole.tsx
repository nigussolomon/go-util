import { useEffect, useState, type KeyboardEvent } from 'react'
import {
  AlertCircle, Braces, Check, Copy, Database, Download, Loader2, Play, Table2, Trash2, X,
} from 'lucide-react'
import { api, describeApiError, type Pipe, type QueryResult, type TableInfo } from '../api/client'
import { useToast } from './Toast'
import Dropdown from './Dropdown'

interface Props {
  initialSql?: string
  pipeId?: string
}

const HISTORY_KEY = 'gopipe.queries'

function loadHistory(): string[] {
  try {
    const raw = localStorage.getItem(HISTORY_KEY)
    const parsed = raw ? JSON.parse(raw) : []
    return Array.isArray(parsed) ? parsed.filter((x) => typeof x === 'string').slice(0, 10) : []
  } catch {
    return []
  }
}

function csvCell(v: any): string {
  const s = v === null || v === undefined ? '' : typeof v === 'object' ? JSON.stringify(v) : String(v)
  return /[",\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
}

function formatCell(v: any): string {
  if (v === null || v === undefined) return '—'
  if (typeof v === 'object') return JSON.stringify(v)
  return String(v)
}

export default function QueryConsole({ initialSql, pipeId }: Props) {
  const { notify } = useToast()
  const [sql, setSql] = useState(initialSql || '')
  const [tables, setTables] = useState<TableInfo[]>([])
  const [result, setResult] = useState<QueryResult | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [view, setView] = useState<'grid' | 'json'>('grid')
  const [history, setHistory] = useState<string[]>(loadHistory)
  const [copied, setCopied] = useState(false)
  const [pipes, setPipes] = useState<Pipe[]>([])
  const [scope, setScope] = useState(pipeId || '')

  useEffect(() => { setScope(pipeId || '') }, [pipeId])
  useEffect(() => {
    api.listPipes().then((res) => setPipes(res.pipes)).catch(() => {})
  }, [])

  useEffect(() => {
    if (initialSql) setSql(initialSql)
  }, [initialSql])

  useEffect(() => {
    let active = true
    api.listTables(scope)
      .then((res) => {
        if (!active) return
        setTables(res.tables)
        if (!initialSql && !sql && res.tables.length > 0) {
          setSql(`SELECT * FROM "${res.tables[0].name}" LIMIT 100`)
        }
      })
      .catch(() => { /* optional convenience */ })
    return () => { active = false }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [scope])

  function remember(statement: string) {
    const next = [statement, ...history.filter((h) => h !== statement)].slice(0, 10)
    setHistory(next)
    try { localStorage.setItem(HISTORY_KEY, JSON.stringify(next)) } catch { /* storage disabled */ }
  }

  function clearHistory() {
    setHistory([])
    try { localStorage.removeItem(HISTORY_KEY) } catch { /* ignore */ }
    notify('Query history cleared', 'info')
  }

  async function run() {
    if (!sql.trim()) return
    setBusy(true)
    setError(null)
    try {
      const res = await api.runQuery(sql, scope)
      setResult(res)
      remember(sql.trim())
    } catch (e) {
      setError(describeApiError(e))
      setResult(null)
    } finally {
      setBusy(false)
    }
  }

  function onKeyDown(event: KeyboardEvent<HTMLTextAreaElement>) {
    if ((event.metaKey || event.ctrlKey) && event.key === 'Enter') {
      event.preventDefault()
      run()
    }
  }

  async function copyJson() {
    if (!result) return
    try {
      await navigator.clipboard.writeText(JSON.stringify(result.rows, null, 2))
      setCopied(true)
      notify('Result JSON copied to clipboard', 'success')
      window.setTimeout(() => setCopied(false), 1600)
    } catch {
      notify('Clipboard unavailable', 'error')
    }
  }

  async function copyCell(v: any) {
    try {
      await navigator.clipboard.writeText(v === null || v === undefined ? '' : typeof v === 'object' ? JSON.stringify(v, null, 2) : String(v))
      notify('Cell value copied', 'success')
    } catch { /* ignore */ }
  }

  function downloadCsv() {
    if (!result) return
    const lines = [result.columns.map(csvCell).join(',')]
    for (const row of result.rows) lines.push(row.map(csvCell).join(','))
    const blob = new Blob([lines.join('\n')], { type: 'text/csv;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = 'go-pipe-query.csv'
    a.click()
    URL.revokeObjectURL(url)
    notify('Downloaded go-pipe-query.csv', 'success')
  }

  return (
    <section>
      <div className="page-header">
        <div className="page-title-block">
          <h1 className="page-title">SQL console</h1>
          <p className="page-subtitle">Run read-only SELECT queries against the landing database.</p>
        </div>
        <div className="row">
          <Dropdown
            ariaLabel="Query namespace"
            value={scope}
            options={[
              { value: '', label: 'Shared data plane' },
              ...pipes.map((p) => ({ value: p.ID, label: p.Name })),
            ]}
            onChange={setScope}
            className="namespace-select"
          />
          <button type="button" className="primary" disabled={busy || !sql.trim()} onClick={run}>
            {busy ? <Loader2 size={14} className="spin" /> : <Play size={14} />}
            <span>{busy ? 'Running…' : 'Run query'}</span>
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

      {tables.length > 0 && (
        <div className="query-bar">
          <span className="query-bar-label">
            <Database size={11} style={{ verticalAlign: '-1px', marginRight: '4px' }} />
            Tables:
          </span>
          {tables.slice(0, 12).map((t) => (
            <button
              key={t.name}
              type="button"
              className="chip"
              title={`Query ${t.name} (${t.estimatedRows.toLocaleString()} rows)`}
              onClick={() => setSql(`SELECT * FROM "${t.name}" LIMIT 100`)}
            >
              {t.name}
            </button>
          ))}
        </div>
      )}

      {history.length > 0 && (
        <div className="query-bar">
          <span className="query-bar-label">Recent:</span>
          {history.map((h, i) => (
            <button key={i} type="button" className="chip" title={h} onClick={() => setSql(h)}>
              {h.split('\n')[0].slice(0, 56)}
            </button>
          ))}
          <button type="button" className="btn-ghost btn-sm" onClick={clearHistory} title="Clear history">
            <Trash2 size={12} /><span>Clear</span>
          </button>
        </div>
      )}

      <div className="code-panel query-editor">
        <div className="code-panel-header">
          <span>query.sql</span>
          <span>Ctrl / Cmd + Enter to run</span>
        </div>
        <textarea
          className="definition-edit query-input"
          aria-label="SQL query"
          placeholder='SELECT * FROM "your_table" LIMIT 100'
          spellCheck={false}
          value={sql}
          onChange={(e) => setSql(e.target.value)}
          onKeyDown={onKeyDown}
        />
      </div>

      {result && (
        <div className="card" style={{ padding: '16px 18px' }}>
          <div className="query-results-head">
            <div className="row">
              <div className="segmented" role="group" aria-label="Result view">
                <button type="button" className={view === 'grid' ? 'active' : ''} onClick={() => setView('grid')}>
                  <Table2 size={13} /><span>Grid</span>
                </button>
                <button type="button" className={view === 'json' ? 'active' : ''} onClick={() => setView('json')}>
                  <Braces size={13} /><span>JSON</span>
                </button>
              </div>
              <span className="muted">
                {result.rowCount.toLocaleString()} row{result.rowCount === 1 ? '' : 's'} · {result.duration}
              </span>
              {result.truncated && <span className="badge partial">truncated</span>}
            </div>
            <div className="row">
              <button type="button" className="secondary btn-sm" onClick={copyJson}>
                {copied ? <Check size={13} /> : <Copy size={13} />}
                <span>{copied ? 'Copied' : 'Copy JSON'}</span>
              </button>
              <button type="button" className="secondary btn-sm" onClick={downloadCsv}>
                <Download size={13} /><span>Export CSV</span>
              </button>
            </div>
          </div>

          {view === 'grid' ? (
            <div className="data-table-wrap">
              <table className="data-table">
                <thead>
                  <tr>
                    {result.columns.map((c) => <th key={c}>{c}</th>)}
                  </tr>
                </thead>
                <tbody>
                  {result.rows.length === 0 ? (
                    <tr>
                      <td colSpan={Math.max(1, result.columns.length)} className="muted" style={{ textAlign: 'center', padding: '24px' }}>
                        Query returned 0 rows.
                      </td>
                    </tr>
                  ) : (
                    result.rows.map((row, i) => (
                      <tr key={i}>
                        {row.map((v, j) => (
                          <td
                            key={j}
                            className="mono cell-clickable"
                            title="Click to copy value"
                            onClick={() => copyCell(v)}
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
          ) : (
            <div className="code-panel">
              <pre className="definition query-json">{JSON.stringify(result.rows, null, 2)}</pre>
            </div>
          )}
        </div>
      )}
    </section>
  )
}
