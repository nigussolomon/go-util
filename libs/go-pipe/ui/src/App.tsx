import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  AlertCircle, FileCode2, KeyRound, Loader2, Play, ScrollText, X,
} from 'lucide-react'
import {
  api, describeApiError, loadAuthToken, setAuthToken, setUnauthorizedHandler,
  type AuthUser, type Pipe, type ProjectInfo,
} from './api/client'
import LoginPage from './components/LoginPage'
import Topbar, { type Crumb } from './components/Topbar'
import Sidebar from './components/Sidebar'
import { ToastProvider } from './components/Toast'
import TablesView from './components/TablesView'
import QueryConsole from './components/QueryConsole'
import Pipes from './components/Pipes'
import DefinitionWizard from './components/DefinitionWizard'
import DefinitionView from './components/DefinitionView'
import RunControl from './components/RunControl'
import Audit from './components/Audit'
import Secrets from './components/Secrets'
import ProjectsView from './components/ProjectsView'
import Dropdown from './components/Dropdown'

type View =
  | { kind: 'list' }
  | { kind: 'new' }
  | { kind: 'detail'; id: string }
  | { kind: 'tables' }
  | { kind: 'query' }
  | { kind: 'projects' }

type DetailTab = 'run' | 'definition' | 'audit' | 'secrets'
type AuthState = 'checking' | 'in' | 'out'
type Theme = 'light' | 'dark'

const THEME_KEY = 'gopipe.theme'

function getInitialTheme(): Theme {
  const attr = document.documentElement.dataset.theme
  if (attr === 'dark' || attr === 'light') return attr
  try {
    const saved = localStorage.getItem(THEME_KEY)
    if (saved === 'dark' || saved === 'light') return saved
  } catch { /* ignore */ }
  return 'light'
}

function parseHash(): { view: View; tab: DetailTab } {
  const raw = window.location.hash.replace(/^#\/?/, '')
  const parts = raw.split('/').filter(Boolean)
  if (parts[0] === 'tables') return { view: { kind: 'tables' }, tab: 'run' }
  if (parts[0] === 'query') return { view: { kind: 'query' }, tab: 'run' }
  if (parts[0] === 'projects') return { view: { kind: 'projects' }, tab: 'run' }
  if (parts[0] === 'pipes' && parts[1] === 'new') return { view: { kind: 'new' }, tab: 'run' }
  if (parts[0] === 'pipes' && parts[1]) {
    const t = parts[2]
    const tab: DetailTab =
      t === 'definition' || t === 'audit' || t === 'secrets' ? t : 'run'
    return { view: { kind: 'detail', id: decodeURIComponent(parts[1]) }, tab }
  }
  return { view: { kind: 'list' }, tab: 'run' }
}

function toHash(view: View, tab: DetailTab): string {
  switch (view.kind) {
    case 'list': return '#/pipes'
    case 'new': return '#/pipes/new'
    case 'detail': return `#/pipes/${encodeURIComponent(view.id)}/${tab}`
    case 'tables': return '#/tables'
    case 'query': return '#/query'
    case 'projects': return '#/projects'
  }
}

const TAB_LABELS: Record<DetailTab, string> = {
  run: 'Run & History',
  definition: 'Definition',
  audit: 'Audit Log',
  secrets: 'Secrets',
}

function AppShell() {
  const initialRoute = useMemo(() => parseHash(), [])
  const [theme, setTheme] = useState<Theme>(getInitialTheme)
  const [auth, setAuth] = useState<AuthState>('checking')
  const [user, setUser] = useState<AuthUser | null>(null)
  const [view, setView] = useState<View>(initialRoute.view)
  const [tab, setTab] = useState<DetailTab>(initialRoute.tab)
  const [pipes, setPipes] = useState<Pipe[]>([])
  const [projects, setProjects] = useState<ProjectInfo[]>([])
  const [activeProjectId, setActiveProjectId] = useState<string | null>(null)
  const [pipe, setPipe] = useState<Pipe | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [querySeed, setQuerySeed] = useState('')
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false)

  useEffect(() => {
    document.documentElement.dataset.theme = theme
    try { localStorage.setItem(THEME_KEY, theme) } catch { /* ignore */ }
  }, [theme])

  // Sync URL hash with current view & tab.
  useEffect(() => {
    const target = toHash(view, tab)
    if (window.location.hash !== target) {
      window.history.replaceState(null, '', target)
    }
  }, [view, tab])

  useEffect(() => {
    const onHashChange = () => {
      const next = parseHash()
      setView(next.view)
      setTab(next.tab)
    }
    window.addEventListener('hashchange', onHashChange)
    return () => window.removeEventListener('hashchange', onHashChange)
  }, [])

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
      .then((result) => {
        setPipes(result.pipes)
        api.listProjects().then((res) => setProjects(res.projects)).catch(() => {})
      })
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
    setPipe((prev) => (prev?.ID === view.id ? prev : null))
    api.getPipe(view.id)
      .then((p) => { if (active) setPipe(p) })
      .catch((err: unknown) => { if (active) setError(describeApiError(err)) })
    return () => { active = false }
  }, [view, auth])

  function toggleTheme() {
    setTheme((prev) => (prev === 'dark' ? 'light' : 'dark'))
  }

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
    setPipe((prev) => (prev?.ID === id ? prev : null))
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

  const crumbs = useMemo<Crumb[]>(() => {
    const goPipes = () => { setError(null); setView({ kind: 'list' }) }
    switch (view.kind) {
      case 'list':
        return [{ label: 'Pipes' }]
      case 'new':
        return [{ label: 'Pipes', onClick: goPipes }, { label: 'New pipe' }]
      case 'detail':
        return [
          { label: 'Pipes', onClick: goPipes },
          { label: pipe?.Name ?? view.id, onClick: () => setTab('run') },
          { label: TAB_LABELS[tab] },
        ]
      case 'tables':
        return [{ label: 'Data Explorer' }, { label: 'Tables' }]
      case 'query':
        return [{ label: 'Data Explorer' }, { label: 'SQL Console' }]
      case 'projects':
        return [{ label: 'Projects' }]
    }
  }, [view, pipe, tab])

  if (auth === 'checking') {
    return (
      <div className="boot">
        <Loader2 size={18} className="spin" />
        <span>Verifying session…</span>
      </div>
    )
  }

  if (auth === 'out') {
    return <LoginPage onLogin={onLogin} theme={theme} onToggleTheme={toggleTheme} />
  }

  return (
    <div className="app-frame">
      <Topbar
        user={user}
        theme={theme}
        crumbs={crumbs}
        onToggleTheme={toggleTheme}
        onToggleMenu={() => setMobileMenuOpen((v) => !v)}
        onHome={() => { setError(null); setView({ kind: 'list' }) }}
        onLogout={logout}
      />

      <div className="workspace-body">
        <Sidebar
          pipes={pipes}
          selectedId={view.kind === 'detail' ? view.id : null}
          view={view.kind}
          mobileOpen={mobileMenuOpen}
          onCloseMobile={() => setMobileMenuOpen(false)}
          onPipes={() => { setError(null); setView({ kind: 'list' }) }}
          onNew={() => { setError(null); setView({ kind: 'new' }) }}
          onSelect={selectPipe}
          onTables={() => { setError(null); setView({ kind: 'tables' }) }}
          onQuery={() => { setError(null); setView({ kind: 'query' }) }}
          projects={projects}
          activeProjectId={activeProjectId}
          onProjects={() => { setError(null); setView({ kind: 'projects' }) }}
          onSelectProject={(id) => {
            setActiveProjectId(id)
            setView({ kind: 'list' })
          }}
        />

        <main className="content">
          <div className="content-inner">
            {error && (
              <div className="banner error" role="alert">
                <AlertCircle size={15} />
                <div className="banner-body">{error}</div>
                <button
                  type="button"
                  className="btn-ghost btn-icon btn-sm"
                  aria-label="Dismiss error"
                  onClick={() => setError(null)}
                >
                  <X size={13} />
                </button>
              </div>
            )}

            {view.kind === 'projects' ? (
              <ProjectsView onSelectProject={(id) => {
                setActiveProjectId(id)
                setView({ kind: 'list' })
              }} />
            ) : view.kind === 'tables' ? (
              <TablesView
                pipeId={pipe?.ID}
                onQueryTable={(table) => {
                  setQuerySeed(`SELECT * FROM "${table}" LIMIT 100`)
                  setView({ kind: 'query' })
                }}
              />
            ) : view.kind === 'query' ? (
              <QueryConsole key={querySeed} initialSql={querySeed} pipeId={pipe?.ID} />
            ) : view.kind === 'new' ? (
              <DefinitionWizard
                mode="create"
                projects={projects}
                onSaved={onRegistered}
                onCancel={() => setView({ kind: 'list' })}
              />
            ) : view.kind === 'detail' ? (
              pipe ? (
                <>
                  <div className="page-header">
                    <div className="page-title-block">
                      <div className="page-title-group">
                        <h1 className="page-title">{pipe.Name}</h1>
                        <span className="version-pill">v{pipe.Version}</span>
                        <span className={`badge ${pipe.Status}`}>
                          <span className={`dot ${pipe.Status}`} aria-hidden="true" />
                          {pipe.Status}
                        </span>
                      </div>
                      <p className="page-subtitle mono">{pipe.ID}</p>
                    </div>
                    <Dropdown
                      ariaLabel="Project"
                      className="project-select"
                      value={pipe.ProjectID || ''}
                      options={[
                        { value: '', label: 'Ungrouped' },
                        ...projects.map((project) => ({ value: project.ID, label: project.Name })),
                      ]}
                      onChange={(projectId) => {
                        api.assignPipe(pipe.ID, projectId)
                          .then((updated) => { setPipe(updated); refresh() })
                          .catch((err: unknown) => setError(describeApiError(err)))
                      }}
                    />
                  </div>

                  <nav className="cf-tabs" aria-label="Pipe sections">
                    <button type="button" className={tab === 'run' ? 'active' : ''} onClick={() => setTab('run')}>
                      <Play size={14} />
                      <span>Run &amp; History</span>
                    </button>
                    <button type="button" className={tab === 'definition' ? 'active' : ''} onClick={() => setTab('definition')}>
                      <FileCode2 size={14} />
                      <span>Definition</span>
                    </button>
                    <button type="button" className={tab === 'audit' ? 'active' : ''} onClick={() => setTab('audit')}>
                      <ScrollText size={14} />
                      <span>Audit Log</span>
                    </button>
                    <button type="button" className={tab === 'secrets' ? 'active' : ''} onClick={() => setTab('secrets')}>
                      <KeyRound size={14} />
                      <span>Secrets</span>
                    </button>
                  </nav>

                  {tab === 'run' && <RunControl pipe={pipe} onPipeChanged={onPipeChanged} />}
                  {tab === 'definition' && (
                    <DefinitionView
                      pipeId={pipe.ID}
                      projects={projects}
                      currentProjectId={pipe.ProjectID || ''}
                      onUpdated={onPipeChanged}
                    />
                  )}
                  {tab === 'audit' && <Audit pipeId={pipe.ID} />}
                  {tab === 'secrets' && <Secrets pipeId={pipe.ID} />}
                </>
              ) : (
                <div className="inline-loading">
                  <Loader2 size={16} className="spin" />
                  <span>Loading pipe…</span>
                </div>
              )
            ) : loading ? (
              <div className="inline-loading">
                <Loader2 size={16} className="spin" />
                <span>Loading pipes…</span>
              </div>
            ) : (
              <Pipes
                pipes={activeProjectId ? pipes.filter((p) => p.ProjectID === activeProjectId) : pipes}
                refreshing={refreshing}
                onRefresh={refresh}
                onSelect={selectPipe}
                onNew={() => setView({ kind: 'new' })}
              />
            )}
          </div>
        </main>
      </div>
    </div>
  )
}

export default function App() {
  return (
    <ToastProvider>
      <AppShell />
    </ToastProvider>
  )
}
