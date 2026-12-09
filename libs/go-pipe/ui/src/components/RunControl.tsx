import { Fragment, useCallback, useEffect, useState } from 'react'
import {
  AlertCircle, CheckCircle2, History, Loader2, Play, Power, PowerOff, RefreshCw, X,
} from 'lucide-react'
import { api, describeApiError, type Pipe, type Run } from '../api/client'
import { formatDuration, formatTimestamp } from '../utils/format'
import { useToast } from './Toast'

interface Props {
  pipe: Pipe
  onPipeChanged: (pipe: Pipe) => void
}

export default function RunControl({ pipe, onPipeChanged }: Props) {
  const { notify } = useToast()
  const [runs, setRuns] = useState<Run[]>([])
  const [loadingRuns, setLoadingRuns] = useState(true)
  const [running, setRunning] = useState(false)
  const [toggling, setToggling] = useState(false)
  const [lastRun, setLastRun] = useState<Run | null>(null)
  const [error, setError] = useState<string | null>(null)

  const loadRuns = useCallback(() => {
    setLoadingRuns(true)
    api.listRuns(pipe.ID)
      .then((result) => setRuns(result.runs))
      .catch((err: unknown) => setError(describeApiError(err)))
      .finally(() => setLoadingRuns(false))
  }, [pipe.ID])

  useEffect(() => {
    setLastRun(null)
    loadRuns()
  }, [loadRuns])

  async function toggle() {
    setToggling(true)
    setError(null)
    try {
      if (pipe.Status === 'enabled') {
        await api.disable(pipe.ID)
        onPipeChanged({ ...pipe, Status: 'disabled' })
        notify(`Disabled ${pipe.Name}`, 'info')
      } else {
        await api.enable(pipe.ID)
        onPipeChanged({ ...pipe, Status: 'enabled' })
        notify(`Enabled ${pipe.Name}`, 'success')
      }
    } catch (err) {
      setError(describeApiError(err))
    } finally {
      setToggling(false)
    }
  }

  async function runNow() {
    setRunning(true)
    setError(null)
    setLastRun(null)
    try {
      const result = await api.run(pipe.ID) // v1 is synchronous; the response has counts only
      setLastRun(result)
      notify(
        result.Status === 'failed'
          ? `Run failed for ${pipe.Name}`
          : `Run finished (${result.Status}) — ${result.Counts.Written} written`,
        result.Status === 'failed' ? 'error' : 'success',
      )
      loadRuns()
    } catch (err) {
      setError(describeApiError(err))
    } finally {
      setRunning(false)
    }
  }

  const busy = running || toggling
  const latest = runs[0] ?? null

  return (
    <section>
      <div className="stat-grid">
        <div className="stat-card">
          <span className="stat-label">Recorded runs</span>
          <span className="stat-value">{runs.length}</span>
          <span className="stat-sub">{latest ? `Last: ${formatTimestamp(latest.StartedAt)}` : 'No runs yet'}</span>
        </div>
        <div className="stat-card">
          <span className="stat-label">Last status</span>
          <div>
            {latest ? (
              <span className={`badge ${latest.Status}`}>{latest.Status}</span>
            ) : (
              <span className="muted">—</span>
            )}
          </div>
          <span className="stat-sub">
            {latest ? formatDuration(latest.StartedAt, latest.FinishedAt) : '—'}
          </span>
        </div>
        <div className="stat-card">
          <span className="stat-label">Last pulled / written</span>
          <span className="stat-value">
            {latest ? `${latest.Counts.Pulled.toLocaleString()} / ${latest.Counts.Written.toLocaleString()}` : '—'}
          </span>
          <span className="stat-sub">Records in latest sync</span>
        </div>
        <div className="stat-card">
          <span className="stat-label">Last rejected / failed</span>
          <span className={`stat-value ${latest && (latest.Counts.Rejected > 0 || latest.Counts.Failed > 0) ? 'count-warn' : ''}`}>
            {latest ? `${latest.Counts.Rejected.toLocaleString()} / ${latest.Counts.Failed.toLocaleString()}` : '—'}
          </span>
          <span className="stat-sub">Validation &amp; sink errors</span>
        </div>
      </div>

      <div className="card">
        <div className="card-header">
          <div>
            <h2>Manual trigger</h2>
          </div>
          <span className={`badge ${pipe.Status}`}>
            <span className={`dot ${pipe.Status}`} aria-hidden="true" />
            {pipe.Status}
          </span>
        </div>
        <p className="card-desc">
          Executes a synchronous full-refresh read-only pull from the configured source and returns execution counts only.
        </p>
        <div className="row">
          <button
            type="button"
            className="primary"
            disabled={busy || pipe.Status !== 'enabled'}
            onClick={runNow}
            title={pipe.Status !== 'enabled' ? 'Enable this pipe before running' : undefined}
          >
            {running ? <Loader2 size={14} className="spin" /> : <Play size={14} />}
            <span>{running ? 'Running…' : 'Run now'}</span>
          </button>
          <button type="button" className="secondary" disabled={busy} onClick={toggle}>
            {toggling ? (
              <Loader2 size={14} className="spin" />
            ) : pipe.Status === 'enabled' ? (
              <PowerOff size={14} />
            ) : (
              <Power size={14} />
            )}
            <span>{pipe.Status === 'enabled' ? 'Disable pipe' : 'Enable pipe'}</span>
          </button>
        </div>
        {pipe.Status !== 'enabled' && (
          <p className="card-hint">Enable this pipe before triggering a manual run.</p>
        )}
      </div>

      {error && (
        <div className="banner error" role="alert">
          <AlertCircle size={15} />
          <div className="banner-body">{error}</div>
          <button
            type="button"
            className="btn-ghost btn-icon btn-sm"
            aria-label="Dismiss"
            onClick={() => setError(null)}
          >
            <X size={13} />
          </button>
        </div>
      )}

      {lastRun && (
        <div className={lastRun.Status === 'failed' ? 'banner error' : 'banner success'} role="status">
          {lastRun.Status === 'failed' ? <AlertCircle size={15} /> : <CheckCircle2 size={15} />}
          <div className="banner-body">
            <div>
              Run finished with status <strong>{lastRun.Status}</strong>
              {lastRun.Error ? ` — ${lastRun.Error}` : ''}
            </div>
            <div className="run-result-metrics">
              <span className="metric-chip">Pulled <strong>{lastRun.Counts.Pulled}</strong></span>
              <span className="metric-chip">Written <strong>{lastRun.Counts.Written}</strong></span>
              <span className="metric-chip">Rejected <strong>{lastRun.Counts.Rejected}</strong></span>
              <span className="metric-chip">Failed <strong>{lastRun.Counts.Failed}</strong></span>
            </div>
          </div>
          <button
            type="button"
            className="btn-ghost btn-icon btn-sm"
            aria-label="Dismiss"
            onClick={() => setLastRun(null)}
          >
            <X size={13} />
          </button>
        </div>
      )}

      <div className="section-header" style={{ marginTop: '24px' }}>
        <h3>Run history</h3>
        <button type="button" className="secondary btn-sm" onClick={loadRuns} disabled={loadingRuns}>
          <RefreshCw size={13} className={loadingRuns ? 'spin' : ''} />
          <span>Refresh</span>
        </button>
      </div>

      {loadingRuns && runs.length === 0 ? (
        <div className="inline-loading">
          <Loader2 size={15} className="spin" />
          <span>Loading run history…</span>
        </div>
      ) : runs.length === 0 ? (
        <div className="empty-state">
          <div className="empty-icon">
            <History size={18} />
          </div>
          <h3>No runs recorded yet</h3>
          <p>Trigger a manual run above to see execution history, durations, and record counts.</p>
        </div>
      ) : (
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                <th>Started</th>
                <th>Duration</th>
                <th>Status</th>
                <th className="num">Pulled</th>
                <th className="num">Written</th>
                <th className="num">Rejected</th>
                <th className="num">Failed</th>
              </tr>
            </thead>
            <tbody>
              {runs.map((run) => (
                <Fragment key={run.ID}>
                  <tr>
                    <td title={run.StartedAt}>{formatTimestamp(run.StartedAt)}</td>
                    <td className="mono muted">{formatDuration(run.StartedAt, run.FinishedAt)}</td>
                    <td><span className={`badge ${run.Status}`}>{run.Status}</span></td>
                    <td className="num">{run.Counts.Pulled.toLocaleString()}</td>
                    <td className="num">{run.Counts.Written.toLocaleString()}</td>
                    <td className={`num ${run.Counts.Rejected > 0 ? 'count-warn' : ''}`}>
                      {run.Counts.Rejected.toLocaleString()}
                    </td>
                    <td className={`num ${run.Counts.Failed > 0 ? 'count-err' : ''}`}>
                      {run.Counts.Failed.toLocaleString()}
                    </td>
                  </tr>
                  {run.Error && (
                    <tr className="run-error-row">
                      <td colSpan={7}>Error: {run.Error}</td>
                    </tr>
                  )}
                </Fragment>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
}
