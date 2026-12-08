import { Layers, LogOut, Plus, User, Workflow } from 'lucide-react'
import type { AuthUser, Pipe } from '../api/client'

interface Props {
  user: AuthUser | null
  pipes: Pipe[]
  selectedId: string | null
  view: 'list' | 'new' | 'detail'
  onPipes: () => void
  onNew: () => void
  onSelect: (id: string) => void
  onLogout: () => void
}

export default function Sidebar({
  user, pipes, selectedId, view, onPipes, onNew, onSelect, onLogout,
}: Props) {
  const label = user?.email ?? user?.identifier ?? user?.name ?? 'account'
  return (
    <aside className="sidebar">
      <div className="sidebar-brand">
        <span className="brand-mark" aria-hidden="true">
          <Workflow size={14} strokeWidth={2.2} />
        </span>
        go-pipe
      </div>

      <nav className="sidebar-nav" aria-label="Primary">
        <div className="sidebar-section">Workspace</div>
        <button type="button" className={view === 'list' ? 'active' : ''} onClick={onPipes}>
          <Layers size={15} strokeWidth={1.85} />
          <span className="nav-label">All pipes</span>
        </button>
        <button type="button" className={view === 'new' ? 'active' : ''} onClick={onNew}>
          <Plus size={15} strokeWidth={1.85} />
          <span className="nav-label">New pipe</span>
        </button>

        {pipes.length > 0 && (
          <>
            <div className="sidebar-section">
              <span>Pipes</span>
              <span className="sidebar-count">{pipes.length}</span>
            </div>
            {pipes.map((pipe) => (
              <button
                type="button"
                key={pipe.ID}
                className={view === 'detail' && selectedId === pipe.ID ? 'active' : ''}
                onClick={() => onSelect(pipe.ID)}
                title={`${pipe.Name} (${pipe.Status})`}
              >
                <span className={`dot ${pipe.Status}`} aria-hidden="true" />
                <span className="nav-label">{pipe.Name}</span>
              </button>
            ))}
          </>
        )}
      </nav>

      <div className="sidebar-footer">
        <div className="sidebar-user" title={label}>
          <User size={13} strokeWidth={1.85} />
          <span>{label}</span>
        </div>
        <button type="button" className="logout" onClick={onLogout}>
          <LogOut size={14} strokeWidth={1.85} />
          <span>Sign out</span>
        </button>
      </div>
    </aside>
  )
}
