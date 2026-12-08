import { Fragment, useCallback, useEffect, useState } from 'react'
import {
  AlertCircle, CheckCircle2, History, Loader2, Play, Power, PowerOff, RefreshCw, X,
} from 'lucide-react'
import { api, describeApiError, type Pipe, type Run } from '../api/client'
import { formatDuration, formatTimestamp } from '../utils/format'

interface Props {
  pipe: Pipe
  onPipeChanged: (pipe: Pipe) => void
}

export default function RunControl({ pipe, onPipeChanged }: Props) {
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
      } else {
        await api.enable(pipe.ID)
        onPipeChanged({ ...pipe, Status: 'enabled' })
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
      loadRuns()
    } catch (err) {
      setError(describeApiError(err))
    } finally {
      setRunning(false)
    }
  }

  const busy = running || toggling

  return (
    <section>
      <div className="card">
        <div className="card-header">
          <h2>Manual trigger</h2>
          <span className={`badge ${pipe.Status}`}>
            <span className={`dot ${pipe.Status}`} aria-hidden="true" />
            {pipe.Status}
          </span>
        </div>
        <p>
          Manual trigger only. The pull is synchronous (full refresh, read-only) and returns counts — never data.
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
            <span>{pipe.Status === 'enabled' ? 'Disable' : 'Enable'}</span>
          </button>
        </div>
        {pipe.Status !== 'enabled' && (
          <p className="card-hint">Enable this pipe to trigger a manual run.</p>
        )}
      </div>

      {error && (
        <div className="error" role="alert">
          <AlertCircle size={15} />
          <div className="banner-body">{error}</div>
        </div>
      )}

      {lastRun && (
        <div className={lastRun.Status === 'failed' ? 'error' : 'success-banner'} role="status">
          {lastRun.Status === 'failed' ? <AlertCircle size={15} /> : <CheckCircle2 size={15} />}
          <div className="banner-body">
            Run finished with status <strong>{lastRun.Status}</strong> — pulled {lastRun.Counts.Pulled},
            written {lastRun.Counts.Written}, rejected {lastRun.Counts.Rejected}, failed {lastRun.Counts.Failed}.
            {lastRun.Error ? ` (${lastRun.Error})` : ''}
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

      <div className="section-header" style={{ marginTop: '22px' }}>
        <h3>Run history</h3>
        <button type="button" className="secondary btn-sm" onClick={loadRuns} disabled={loadingRuns}>
          <RefreshCw size={13} className={loadingRuns ? 'spin' : ''} />
          <span>Refresh</span>
        </button>
      </div>

      {runs.length === 0 ? (
        <div className="empty-state">
          <div className="empty-icon">
            <History size={18} />
          </div>
          <h3>No runs yet</h3>
          <p className="muted">Trigger a manual run above to record execution history and counts.</p>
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
                    <td className="num">{run.Counts.Pulled}</td>
                    <td className="num">{run.Counts.Written}</td>
                    <td className={`num ${run.Counts.Rejected > 0 ? 'count-warn' : ''}`}>
                      {run.Counts.Rejected}
                    </td>
                    <td className={`num ${run.Counts.Failed > 0 ? 'count-err' : ''}`}>
                      {run.Counts.Failed}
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
