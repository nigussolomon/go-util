import { useEffect, useMemo, useState } from 'react'
import { Database, FolderKanban, Layers, Plus, Search, Terminal, Workflow, X } from 'lucide-react'
import type { Pipe, ProjectInfo } from '../api/client'

interface Props {
  pipes: Pipe[]
  selectedId: string | null
  view: 'list' | 'new' | 'detail' | 'tables' | 'query' | 'projects'
  projects: ProjectInfo[]
  activeProjectId: string | null
  mobileOpen: boolean
  onCloseMobile: () => void
  onPipes: () => void
  onNew: () => void
  onSelect: (id: string) => void
  onTables: () => void
  onQuery: () => void
  onProjects: () => void
  onSelectProject: (id: string) => void
}

export default function Sidebar({
  pipes, selectedId, view, mobileOpen, onCloseMobile,
  onPipes, onNew, onSelect, onTables, onQuery, projects, activeProjectId, onProjects, onSelectProject,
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

  const visiblePipes = useMemo(() => {
    const q = filter.trim().toLowerCase()
    if (!q) return pipes
    return pipes.filter((p) => p.Name.toLowerCase().includes(q))
  }, [pipes, filter])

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
              <Workflow size={14} strokeWidth={2.2} />
            </span>
            <span>go-pipe</span>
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
          <div className="sidebar-section">Pipelines</div>
          <button type="button" className={view === 'list' ? 'active' : ''} onClick={() => nav(onPipes)}>
            <Layers size={15} strokeWidth={1.85} />
            <span className="nav-label">All pipes</span>
            {pipes.length > 0 && <span className="sidebar-count">{pipes.length}</span>}
          </button>
          <button type="button" className={view === 'new' ? 'active' : ''} onClick={() => nav(onNew)}>
            <Plus size={15} strokeWidth={1.85} />
            <span className="nav-label">New pipe</span>
          </button>

          <div className="sidebar-section">Projects</div>
          <button type="button" className={view === 'projects' ? 'active' : ''} onClick={() => nav(onProjects)}>
            <FolderKanban size={15} strokeWidth={1.85} />
            <span className="nav-label">Manage projects</span>
          </button>
          {projects.map((project) => (
            <button
              type="button"
              key={project.ID}
              className={activeProjectId === project.ID && view === 'list' ? 'active' : ''}
              onClick={() => nav(() => onSelectProject(project.ID))}
              title={project.Name}
            >
              <span className="color-dot" style={{ background: project.Color || '#62666d' }} aria-hidden="true" />
              <span className="nav-label">{project.Name}</span>
              <span className="sidebar-count">{project.PipeCount}</span>
            </button>
          ))}

          <div className="sidebar-section">Data Explorer</div>
          <button type="button" className={view === 'tables' ? 'active' : ''} onClick={() => nav(onTables)}>
            <Database size={15} strokeWidth={1.85} />
            <span className="nav-label">Tables</span>
          </button>
          <button type="button" className={view === 'query' ? 'active' : ''} onClick={() => nav(onQuery)}>
            <Terminal size={15} strokeWidth={1.85} />
            <span className="nav-label">SQL console</span>
          </button>

          {pipes.length > 0 && (
            <>
              <div className="sidebar-section">
                <span>Registered Pipes</span>
                <span className="sidebar-count">{pipes.length}</span>
              </div>
              {pipes.length >= 5 && (
                <div className="sidebar-search">
                  <div className="input-wrap has-leading">
                    <span className="input-leading" aria-hidden="true">
                      <Search size={12} />
                    </span>
                    <input
                      type="search"
                      aria-label="Filter sidebar pipes"
                      placeholder="Quick jump…"
                      value={filter}
                      onChange={(e) => setFilter(e.target.value)}
                    />
                  </div>
                </div>
              )}
              {visiblePipes.length === 0 ? (
                <div className="sidebar-empty-hint">No pipes match “{filter.trim()}”</div>
              ) : (
                visiblePipes.map((pipe) => (
                  <button
                    type="button"
                    key={pipe.ID}
                    className={view === 'detail' && selectedId === pipe.ID ? 'active' : ''}
                    onClick={() => nav(() => onSelect(pipe.ID))}
                    title={`${pipe.Name} (${pipe.Status})`}
                  >
                    <span className={`dot ${pipe.Status}`} aria-hidden="true" />
                    <span className="nav-label">{pipe.Name}</span>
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
