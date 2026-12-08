import { useCallback, useEffect, useState } from 'react'
import {
  AlertCircle, ArrowLeft, FileCode2, KeyRound, Loader2, Play, ScrollText,
} from 'lucide-react'
import {
  api, describeApiError, loadAuthToken, setAuthToken, setUnauthorizedHandler,
  type AuthUser, type Pipe,
} from './api/client'
import LoginPage from './components/LoginPage'
import Sidebar from './components/Sidebar'
import Pipes from './components/Pipes'
import DefinitionWizard from './components/DefinitionWizard'
import DefinitionView from './components/DefinitionView'
import RunControl from './components/RunControl'
import Audit from './components/Audit'
import Secrets from './components/Secrets'

type View = { kind: 'list' } | { kind: 'new' } | { kind: 'detail'; id: string }
type DetailTab = 'run' | 'definition' | 'audit' | 'secrets'
type AuthState = 'checking' | 'in' | 'out'

export default function App() {
  const [auth, setAuth] = useState<AuthState>('checking')
  const [user, setUser] = useState<AuthUser | null>(null)
  const [view, setView] = useState<View>({ kind: 'list' })
  const [tab, setTab] = useState<DetailTab>('run')
  const [pipes, setPipes] = useState<Pipe[]>([])
  const [pipe, setPipe] = useState<Pipe | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)

  // Any 401 from the API ends the session and returns to the login page.
  useEffect(() => {
    setUnauthorizedHandler(() => {
      setAuthToken('')
      setUser(null)
      setAuth('out')
    })
    return () => setUnauthorizedHandler(() => {})
  }, [])

  // Verify a stored token with /auth/me before showing anything.
  useEffect(() => {
    if (!loadAuthToken()) {
      setAuth('out')
      return
    }
    let active = true
    api.me()
      .then((res) => {
        if (!active) return
        setUser(res.data)
        setAuth('in')
      })
      .catch(() => {
        if (!active) return
        setAuthToken('')
        setAuth('out')
      })
    return () => { active = false }
  }, [])

  const refresh = useCallback(() => {
    setRefreshing(true)
    setError(null)
    api.listPipes()
      .then((result) => setPipes(result.pipes))
      .catch((err: unknown) => setError(describeApiError(err)))
      .finally(() => {
        setLoading(false)
        setRefreshing(false)
      })
  }, [])

  useEffect(() => {
    if (auth === 'in') refresh()
  }, [auth, refresh])

  useEffect(() => {
    if (view.kind !== 'detail' || auth !== 'in') return
    let active = true
    api.getPipe(view.id)
      .then((p) => { if (active) setPipe(p) })
      .catch((err: unknown) => { if (active) setError(describeApiError(err)) })
    return () => { active = false }
  }, [view, auth])

  async function onLogin() {
    try {
      const res = await api.me()
      setUser(res.data)
      setError(null)
      setAuth('in')
    } catch (err) {
      setAuthToken('')
      setError(describeApiError(err))
    }
  }

  function logout() {
    setAuthToken('')
    setUser(null)
    setAuth('out')
    setPipes([])
    setPipe(null)
    setView({ kind: 'list' })
  }

  function selectPipe(id: string) {
    setTab('run')
    setPipe(null)
    setError(null)
    setView({ kind: 'detail', id })
  }

  function onRegistered(created: Pipe) {
    refresh()
    selectPipe(created.ID)
  }

  function onPipeChanged(updated: Pipe) {
    setPipe(updated)
    setPipes((prev) => prev.map((p) => (p.ID === updated.ID ? updated : p)))
  }

  if (auth === 'checking') {
    return (
      <div className="boot">
        <Loader2 size={16} className="spin" />
        <span>Checking session…</span>
      </div>
    )
  }
  if (auth === 'out') {
    return <LoginPage onLogin={onLogin} />
  }

  return (
    <div className="shell">
      <Sidebar
        user={user}
        pipes={pipes}
        selectedId={view.kind === 'detail' ? view.id : null}
        view={view.kind}
        onPipes={() => { setError(null); setView({ kind: 'list' }) }}
        onNew={() => { setError(null); setView({ kind: 'new' }) }}
        onSelect={selectPipe}
        onLogout={logout}
      />
      <main className="content">
        <div className="content-inner">
          {error && (
            <div className="error" role="alert">
              <AlertCircle size={15} />
              <div className="banner-body">{error}</div>
            </div>
          )}

          {view.kind === 'new' ? (
            <DefinitionWizard mode="create" onSaved={onRegistered} onCancel={() => setView({ kind: 'list' })} />
          ) : view.kind === 'detail' ? (
            pipe ? (
              <>
                <button
                  type="button"
                  className="btn-ghost back-btn"
                  onClick={() => setView({ kind: 'list' })}
                >
                  <ArrowLeft size={13} />
                  <span>All pipes</span>
                </button>
                <div className="page-header">
                  <div className="page-title-group">
                    <h1 className="page-title">{pipe.Name}</h1>
                    <span className="version-pill">v{pipe.Version}</span>
                    <span className={`badge ${pipe.Status}`}>
                      <span className={`dot ${pipe.Status}`} aria-hidden="true" />
                      {pipe.Status}
                    </span>
                  </div>
                </div>
                <nav className="tabs" aria-label="Pipe sections">
                  <button type="button" className={tab === 'run' ? 'active' : ''} onClick={() => setTab('run')}>
                    <Play size={13} />
                    <span>Run</span>
                  </button>
                  <button type="button" className={tab === 'definition' ? 'active' : ''} onClick={() => setTab('definition')}>
                    <FileCode2 size={13} />
                    <span>Definition</span>
                  </button>
                  <button type="button" className={tab === 'audit' ? 'active' : ''} onClick={() => setTab('audit')}>
                    <ScrollText size={13} />
                    <span>Audit</span>
                  </button>
                  <button type="button" className={tab === 'secrets' ? 'active' : ''} onClick={() => setTab('secrets')}>
                    <KeyRound size={13} />
                    <span>Secrets</span>
                  </button>
                </nav>
                {tab === 'run' && <RunControl pipe={pipe} onPipeChanged={onPipeChanged} />}
                {tab === 'definition' && <DefinitionView pipeId={pipe.ID} onUpdated={onPipeChanged} />}
                {tab === 'audit' && <Audit pipeId={pipe.ID} />}
                {tab === 'secrets' && <Secrets pipeId={pipe.ID} />}
              </>
            ) : (
              <div className="inline-loading">
                <Loader2 size={15} className="spin" />
                <span>Loading pipe…</span>
              </div>
            )
          ) : loading ? (
            <div className="inline-loading">
              <Loader2 size={15} className="spin" />
              <span>Loading pipes…</span>
            </div>
          ) : (
            <Pipes
              pipes={pipes}
              refreshing={refreshing}
              onRefresh={refresh}
              onSelect={selectPipe}
              onNew={() => setView({ kind: 'new' })}
            />
          )}
        </div>
      </main>
    </div>
  )
}
