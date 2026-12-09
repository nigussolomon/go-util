import { useCallback, useEffect, useState } from 'react'
import { AlertCircle, FolderKanban, Loader2, Plus, Trash2 } from 'lucide-react'
import { api, describeApiError, type ProjectInfo } from '../api/client'

interface Props {
  onSelectProject: (id: string) => void
}

const COLORS = ['#8b95e8', '#5e6ad2', '#4cb782', '#f2c94c', '#eb6f78', '#62666d']

export default function ProjectsView({ onSelectProject }: Props) {
  const [projects, setProjects] = useState<ProjectInfo[]>([])
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [color, setColor] = useState(COLORS[0])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(() => {
    setBusy(true)
    api.listProjects()
      .then((res) => setProjects(res.projects))
      .catch((e: unknown) => setError(describeApiError(e)))
      .finally(() => setBusy(false))
  }, [])

  useEffect(() => { load() }, [load])

  async function create() {
    if (!name.trim()) return
    setBusy(true)
    setError(null)
    try {
      await api.createProject(name.trim(), description.trim(), color)
      setName(''); setDescription(''); setColor(COLORS[0])
      load()
    } catch (e) {
      setError(describeApiError(e))
    } finally {
      setBusy(false)
    }
  }

  async function remove(project: ProjectInfo) {
    if (!window.confirm(`Delete project "${project.Name}"? Its pipes will be ungrouped, not deleted.`)) return
    setError(null)
    try {
      await api.deleteProject(project.ID)
      load()
    } catch (e) {
      setError(describeApiError(e))
    }
  }

  return (
    <section>
      <div className="page-header">
        <div className="page-title-block">
          <h2>Projects</h2>
          <p className="muted">Group pipes by purpose — a pipe belongs to at most one project.</p>
        </div>
      </div>

      {error && <div className="error" role="alert"><AlertCircle size={15} /><div className="banner-body">{error}</div></div>}

      <div className="project-create">
        <div className="wz-grid">
          <label className="field"><span className="field-label">Name</span>
            <input value={name} onChange={(e) => setName(e.target.value)} placeholder="Analytics" /></label>
          <label className="field"><span className="field-label">Description</span>
            <input value={description} onChange={(e) => setDescription(e.target.value)} placeholder="Training data pulls" /></label>
        </div>
        <div className="project-actions">
          <div className="row">
            {COLORS.map((c) => (
              <button key={c} type="button" className={`color-dot ${color === c ? 'active' : ''}`}
                style={{ background: c }} aria-label={`Color ${c}`} onClick={() => setColor(c)} />
            ))}
          </div>
          <button type="button" className="primary btn-sm" disabled={busy || !name.trim()} onClick={create}>
            {busy ? <Loader2 size={13} className="spin" /> : <Plus size={13} />}<span>New project</span>
          </button>
        </div>
      </div>

      {busy && projects.length === 0 ? (
        <div className="inline-loading"><Loader2 size={15} className="spin" /><span>Loading projects…</span></div>
      ) : projects.length === 0 ? (
        <div className="empty-state"><FolderKanban size={18} /><h3>No projects yet</h3><p>Create one above, then assign pipes from their detail page.</p></div>
      ) : (
        <div className="project-list">
          {projects.map((p) => (
            <div className="project-card" key={p.ID}>
              <span className="color-dot" style={{ background: p.Color || '#62666d' }} />
              <div className="project-info">
                <button type="button" className="link" onClick={() => onSelectProject(p.ID)}>{p.Name}</button>
                <span className="muted">{p.Description || 'No description'} · {p.PipeCount} pipe{p.PipeCount === 1 ? '' : 's'}</span>
              </div>
              <button type="button" className="btn-ghost btn-icon btn-sm" title="Delete project" onClick={() => remove(p)}><Trash2 size={13} /></button>
            </div>
          ))}
        </div>
      )}
    </section>
  )
}
