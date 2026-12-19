import { useEffect, useMemo, useState } from 'react'
import { Bot, LayoutList, Plus, Search, X } from 'lucide-react'
import type { Bot as BotModel } from '../api/client'

interface Props {
  bots: BotModel[]
  selectedId: string | null
  view: 'list' | 'detail'
  mobileOpen: boolean
  onCloseMobile: () => void
  onBots: () => void
  onNewBot: () => void
  onSelect: (id: string) => void
}

export default function Sidebar({
  bots, selectedId, view, mobileOpen, onCloseMobile,
  onBots, onNewBot, onSelect,
}: Props) {
  const [filter, setFilter] = useState('')

  useEffect(() => {
    if (!mobileOpen) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onCloseMobile()
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [mobileOpen, onCloseMobile])

  const visibleBots = useMemo(() => {
    const q = filter.trim().toLowerCase()
    if (!q) return bots
    return bots.filter(
      (b) => b.name.toLowerCase().includes(q) || b.slug.toLowerCase().includes(q),
    )
  }, [bots, filter])

  function nav(action: () => void) {
    action()
    onCloseMobile()
  }

  return (
    <>
      <div
        className={`sidebar-backdrop ${mobileOpen ? 'open' : ''}`}
        onClick={onCloseMobile}
        aria-hidden="true"
      />
      <aside className={`sidebar ${mobileOpen ? 'open' : ''}`} aria-label="Sidebar navigation">
        <div className="sidebar-mobile-head">
          <div className="login-brand">
            <span className="brand-mark" aria-hidden="true">
              <Bot size={14} strokeWidth={2.2} />
            </span>
            <span>go-bot</span>
          </div>
          <button
            type="button"
            className="btn-ghost btn-icon btn-sm"
            aria-label="Close navigation menu"
            onClick={onCloseMobile}
          >
            <X size={16} />
          </button>
        </div>

        <nav className="sidebar-nav" aria-label="Primary">
          <div className="sidebar-section">Bot Management</div>
          <button type="button" className={view === 'list' ? 'active' : ''} onClick={() => nav(onBots)}>
            <LayoutList size={15} strokeWidth={1.85} />
            <span className="nav-label">All bots</span>
            {bots.length > 0 && <span className="sidebar-count">{bots.length}</span>}
          </button>
          <button type="button" onClick={() => nav(onNewBot)}>
            <Plus size={15} strokeWidth={1.85} />
            <span className="nav-label">New bot</span>
          </button>

          {bots.length > 0 && (
            <>
              <div className="sidebar-section">
                <span>Registered Bots</span>
                <span className="sidebar-count">{bots.length}</span>
              </div>
              {bots.length >= 5 && (
                <div className="sidebar-search">
                  <div className="input-wrap has-leading">
                    <span className="input-leading" aria-hidden="true">
                      <Search size={12} />
                    </span>
                    <input
                      type="search"
                      aria-label="Filter sidebar bots"
                      placeholder="Quick jump…"
                      value={filter}
                      onChange={(e) => setFilter(e.target.value)}
                    />
                  </div>
                </div>
              )}
              {visibleBots.length === 0 ? (
                <div className="sidebar-empty-hint">No bots match “{filter.trim()}”</div>
              ) : (
                visibleBots.map((bot) => (
                  <button
                    type="button"
                    key={bot.id}
                    className={view === 'detail' && selectedId === bot.id ? 'active' : ''}
                    onClick={() => nav(() => onSelect(bot.id))}
                    title={`${bot.name} (${bot.enabled ? 'enabled' : 'disabled'})`}
                  >
                    <span className={`dot ${bot.enabled ? 'enabled' : 'disabled'}`} aria-hidden="true" />
                    <span className="nav-label">{bot.name}</span>
                  </button>
                ))
              )}
            </>
          )}
        </nav>
      </aside>
    </>
  )
}
