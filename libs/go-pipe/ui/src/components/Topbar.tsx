import { Fragment } from 'react'
import { ChevronRight, LogOut, Menu, Moon, Sun, User, Workflow } from 'lucide-react'
import type { AuthUser } from '../api/client'

export interface Crumb {
  label: string
  onClick?: () => void
}

interface Props {
  user: AuthUser | null
  theme: 'light' | 'dark'
  crumbs: Crumb[]
  onToggleTheme: () => void
  onToggleMenu: () => void
  onHome: () => void
  onLogout: () => void
}

export default function Topbar({
  user, theme, crumbs, onToggleTheme, onToggleMenu, onHome, onLogout,
}: Props) {
  const label = user?.email ?? user?.identifier ?? user?.name ?? 'account'

  return (
    <header className="topbar">
      <div className="topbar-left">
        <button
          type="button"
          className="btn-ghost btn-icon topbar-menu-btn"
          aria-label="Open navigation menu"
          onClick={onToggleMenu}
        >
          <Menu size={18} />
        </button>

        <button type="button" className="topbar-brand" onClick={onHome}>
          <span className="brand-mark" aria-hidden="true">
            <Workflow size={15} strokeWidth={2.2} />
          </span>
          <span>go-pipe</span>
        </button>

        {crumbs.length > 0 && (
          <>
            <span className="topbar-divider" aria-hidden="true" />
            <nav className="breadcrumbs" aria-label="Breadcrumb">
              {crumbs.map((crumb, idx) => {
                const isLast = idx === crumbs.length - 1
                return (
                  <Fragment key={`${crumb.label}-${idx}`}>
                    {idx > 0 && <ChevronRight size={13} className="crumb-sep" aria-hidden="true" />}
                    {crumb.onClick && !isLast ? (
                      <button type="button" onClick={crumb.onClick}>
                        {crumb.label}
                      </button>
                    ) : (
                      <span className={isLast ? 'crumb-current' : ''}>{crumb.label}</span>
                    )}
                  </Fragment>
                )
              })}
            </nav>
          </>
        )}
      </div>

      <div className="topbar-right">
        <button
          type="button"
          className="btn-ghost btn-icon"
          onClick={onToggleTheme}
          title={theme === 'dark' ? 'Switch to light mode' : 'Switch to dark mode'}
          aria-label={theme === 'dark' ? 'Switch to light mode' : 'Switch to dark mode'}
        >
          {theme === 'dark' ? <Sun size={16} /> : <Moon size={16} />}
        </button>

        <div className="user-chip" title={label}>
          <User size={13} />
          <span>{label}</span>
        </div>

        <button
          type="button"
          className="btn-ghost btn-sm"
          onClick={onLogout}
          title="Sign out"
        >
          <LogOut size={14} />
          <span>Sign out</span>
        </button>
      </div>
    </header>
  )
}
