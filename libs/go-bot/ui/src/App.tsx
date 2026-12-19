import { useCallback, useEffect, useMemo, useState } from 'react'
import { AlertCircle, Loader2, X } from 'lucide-react'
import {
  api,
  describeApiError,
  setUnauthorizedHandler,
  type AuthUser,
  type Bot,
} from './api/client'
import LoginPage from './components/LoginPage'
import Sidebar from './components/Sidebar'
import Topbar, { type Crumb } from './components/Topbar'
import Bots from './components/Bots'
import BotDetail, { type DetailTab } from './components/BotDetail'
import { ToastProvider } from './components/Toast'

type View = { kind: 'list' } | { kind: 'detail'; id: string }
type AuthState = 'checking' | 'in' | 'out'
type Theme = 'light' | 'dark'

const THEME_KEY = 'gobot.theme'

function initialTheme(): Theme {
  const attr = document.documentElement.dataset.theme
  if (attr === 'dark' || attr === 'light') return attr
  return 'light'
}

function parseHash(): { view: View; tab: DetailTab } {
  const parts = window.location.hash.replace(/^#\/?/, '').split('/').filter(Boolean)
  if (parts[0] === 'bots' && parts[1]) {
    const t = parts[2]
    const tab: DetailTab = t === 'queue' || t === 'audit' ? t : 'overview'
    return { view: { kind: 'detail', id: decodeURIComponent(parts[1]) }, tab }
  }
  return { view: { kind: 'list' }, tab: 'overview' }
}

function toHash(view: View, tab: DetailTab): string {
  return view.kind === 'list' ? '#/bots' : `#/bots/${encodeURIComponent(view.id)}/${tab}`
}

const TAB_LABELS: Record<DetailTab, string> = {
  overview: 'Overview',
  queue: 'Queue & Updates',
  audit: 'Audit Log',
}

interface ShellProps {
  user: AuthUser | null
  theme: Theme
  onToggleTheme: () => void
  onSignOut: () => void
}

function Shell({ user, theme, onToggleTheme, onSignOut }: ShellProps) {
  const initial = useMemo(() => parseHash(), [])
  const [view, setView] = useState<View>(initial.view)
  const [tab, setTab] = useState<DetailTab>(initial.tab)
  const [bots, setBots] = useState<Bot[]>([])
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false)
  const [createTrigger, setCreateTrigger] = useState(0)

  const refreshBots = useCallback(() => {
    setRefreshing(true)
    setError(null)
    api.listBots()
      .then((res) => setBots(res.items))
      .catch((err: unknown) => setError(describeApiError(err)))
      .finally(() => {
        setLoading(false)
        setRefreshing(false)
      })
  }, [])

  useEffect(() => {
    refreshBots()
  }, [refreshBots])

  useEffect(() => {
    const onHashChange = () => {
      const next = parseHash()
      setView(next.view)
      setTab(next.tab)
    }
    window.addEventListener('hashchange', onHashChange)
    return () => window.removeEventListener('hashchange', onHashChange)
  }, [])

  useEffect(() => {
    const target = toHash(view, tab)
    if (window.location.hash !== target) window.history.replaceState(null, '', target)
  }, [view, tab])

  function selectBot(id: string) {
    setTab('overview')
    setError(null)
    setView({ kind: 'detail', id })
  }

  function onBotChanged(updated: Bot) {
    setBots((prev) => prev.map((b) => (b.id === updated.id ? updated : b)))
  }

  function onBotDeleted(deletedId: string) {
    setBots((prev) => prev.filter((b) => b.id !== deletedId))
    if (view.kind === 'detail' && view.id === deletedId) {
      setView({ kind: 'list' })
    }
  }

  const activeBot = useMemo(
    () => (view.kind === 'detail' ? bots.find((b) => b.id === view.id) ?? null : null),
    [bots, view],
  )

  const crumbs = useMemo<Crumb[]>(() => {
    const goList = () => { setError(null); setView({ kind: 'list' }) }
    if (view.kind === 'list') return [{ label: 'Bots' }]
    return [
      { label: 'Bots', onClick: goList },
      { label: activeBot?.name ?? view.id, onClick: () => setTab('overview') },
      { label: TAB_LABELS[tab] },
    ]
  }, [view, activeBot, tab])

  return (
    <div className="app-frame">
      <Topbar
        user={user}
        theme={theme}
        crumbs={crumbs}
        onToggleTheme={onToggleTheme}
        onToggleMenu={() => setMobileMenuOpen((v) => !v)}
        onHome={() => { setError(null); setView({ kind: 'list' }) }}
        onLogout={onSignOut}
      />
      <div className="workspace-body">
        <Sidebar
          bots={bots}
          selectedId={view.kind === 'detail' ? view.id : null}
          view={view.kind}
          mobileOpen={mobileMenuOpen}
          onCloseMobile={() => setMobileMenuOpen(false)}
          onBots={() => { setError(null); setView({ kind: 'list' }) }}
          onNewBot={() => {
            setError(null)
            setView({ kind: 'list' })
            setCreateTrigger((n) => n + 1)
          }}
          onSelect={selectBot}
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

            {view.kind === 'list' ? (
              <Bots
                bots={bots}
                loading={loading}
                refreshing={refreshing}
                openCreateSignal={createTrigger}
                onRefresh={refreshBots}
                onSelect={selectBot}
                onBotChanged={onBotChanged}
                onBotDeleted={onBotDeleted}
              />
            ) : (
              <BotDetail
                id={view.id}
                tab={tab}
                onTabChange={setTab}
                onBotChanged={onBotChanged}
                onBotDeleted={onBotDeleted}
              />
            )}
          </div>
        </main>
      </div>
    </div>
  )
}

export default function App() {
  const [state, setState] = useState<AuthState>('checking')
  const [user, setUser] = useState<AuthUser | null>(null)
  const [theme, setTheme] = useState<Theme>(initialTheme)

  const checkSession = useCallback(() => {
    api.me()
      .then((loaded) => {
        setUser(loaded)
        setState('in')
      })
      .catch(() => {
        setUser(null)
        setState('out')
      })
  }, [])

  useEffect(() => {
    checkSession()
    setUnauthorizedHandler(() => {
      setUser(null)
      setState('out')
    })
    return () => setUnauthorizedHandler(() => {})
  }, [checkSession])

  useEffect(() => {
    document.documentElement.dataset.theme = theme
    try {
      window.localStorage.setItem(THEME_KEY, theme)
    } catch {
      // Theme persistence is best-effort.
    }
  }, [theme])

  async function signOut() {
    await api.logout().catch(() => {})
    setUser(null)
    setState('out')
  }

  function toggleTheme() {
    setTheme((current) => (current === 'dark' ? 'light' : 'dark'))
  }

  if (state === 'checking') {
    return (
      <div className="boot">
        <Loader2 size={18} className="spin" />
        <span>Verifying session…</span>
      </div>
    )
  }

  if (state === 'out') {
    return (
      <LoginPage
        theme={theme}
        onToggleTheme={toggleTheme}
        onSuccess={checkSession}
      />
    )
  }

  return (
    <ToastProvider>
      <Shell
        user={user}
        theme={theme}
        onToggleTheme={toggleTheme}
        onSignOut={signOut}
      />
    </ToastProvider>
  )
}
