import { useCallback, useEffect, useMemo, useState } from 'react'
import { AlertCircle, Check, Copy, Loader2, Pencil } from 'lucide-react'
import { api, describeApiError, type Pipe, type ProjectInfo } from '../api/client'
import DefinitionWizard from './DefinitionWizard'
import { useToast } from './Toast'

interface Props {
  pipeId: string
  projects?: ProjectInfo[]
  currentProjectId?: string
  onUpdated?: (pipe: Pipe) => void
}

export default function DefinitionView({ pipeId, projects = [], currentProjectId = '', onUpdated }: Props) {
  const { notify } = useToast()
  const [def, setDef] = useState<any>(null)
  const [text, setText] = useState('')
  const [loading, setLoading] = useState(true)
  const [editing, setEditing] = useState(false)
  const [copied, setCopied] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(() => {
    let active = true
    setLoading(true)
    setError(null)
    api.getDefinition(pipeId)
      .then((d) => {
        if (!active) return
        setDef(d)
        setText(JSON.stringify(d, null, 2))
      })
      .catch((err: unknown) => { if (active) setError(describeApiError(err)) })
      .finally(() => { if (active) setLoading(false) })
    return () => { active = false }
  }, [pipeId])

  useEffect(() => load(), [load])

  const summary = useMemo(() => {
    if (!def || typeof def !== 'object') return null
    const sourceType = def?.source?.type || '—'
    const authType = def?.source?.auth?.type || 'none'
    const targetTable = def?.mapping?.target?.table || '—'
    const schemaCount = Array.isArray(def?.schema?.fields) ? def.schema.fields.length : 0
    const mappingCount = Array.isArray(def?.mapping?.fields) ? def.mapping.fields.length : 0
    const stageCount = Array.isArray(def?.pipeline?.stages) ? def.pipeline.stages.length : 0
    const encryptedFields = Array.isArray(def?.policy?.encryption?.fields)
      ? def.policy.encryption.fields.length
      : 0
    return { sourceType, authType, targetTable, schemaCount, mappingCount, stageCount, encryptedFields }
  }, [def])

  async function copyJson() {
    if (!text) return
    try {
      await navigator.clipboard.writeText(text)
      setCopied(true)
      notify('Definition JSON copied to clipboard', 'success')
      window.setTimeout(() => setCopied(false), 1800)
    } catch {
      notify('Clipboard unavailable', 'error')
    }
  }

  if (editing) {
    return (
      <DefinitionWizard
        mode="edit"
        pipeId={pipeId}
        initial={def}
        projects={projects}
        currentProjectId={currentProjectId}
        onSaved={(pipe) => {
          onUpdated?.(pipe)
          setEditing(false)
          notify('Pipe definition updated', 'success')
          load()
        }}
        onCancel={() => setEditing(false)}
      />
    )
  }

  return (
    <section>
      <div className="section-header">
        <div>
          <h2>Definition</h2>
        </div>
        {!loading && !error && (
          <button type="button" className="primary btn-sm" onClick={() => setEditing(true)}>
            <Pencil size={13} />
            <span>Edit definition</span>
          </button>
        )}
      </div>

      {error && (
        <div className="error" role="alert">
          <AlertCircle size={15} />
          <div className="banner-body">{error}</div>
        </div>
      )}

      {loading ? (
        <div className="inline-loading">
          <Loader2 size={15} className="spin" />
          <span>Loading definition…</span>
        </div>
      ) : (
        <>
          {summary && (
            <div className="card">
              <div className="meta-grid">
                <div className="meta-item">
                  <span className="meta-label">Source</span>
                  <span className="meta-value">
                    <span className="badge orange">{summary.sourceType}</span>
                  </span>
                </div>
                <div className="meta-item">
                  <span className="meta-label">Auth</span>
                  <span className="meta-value mono">{summary.authType}</span>
                </div>
                <div className="meta-item">
                  <span className="meta-label">Landing table</span>
                  <span className="meta-value mono">{summary.targetTable}</span>
                </div>
                <div className="meta-item">
                  <span className="meta-label">Schema / Mappings</span>
                  <span className="meta-value mono">
                    {summary.schemaCount} fields · {summary.mappingCount} mapped
                  </span>
                </div>
                <div className="meta-item">
                  <span className="meta-label">Preprocessing</span>
                  <span className="meta-value">
                    {summary.stageCount > 0 ? `${summary.stageCount} stage${summary.stageCount === 1 ? '' : 's'}` : 'None'}
                  </span>
                </div>
                <div className="meta-item">
                  <span className="meta-label">Encryption</span>
                  <span className="meta-value">
                    {summary.encryptedFields > 0 ? `${summary.encryptedFields} encrypted` : 'None'}
                  </span>
                </div>
              </div>
            </div>
          )}

          <div className="code-panel">
            <div className="code-panel-header">
              <span>definition.json</span>
              <button type="button" className="btn-sm" onClick={copyJson}>
                {copied ? <Check size={13} /> : <Copy size={13} />}
                <span>{copied ? 'Copied' : 'Copy JSON'}</span>
              </button>
            </div>
            <pre className="definition">{text}</pre>
          </div>
        </>
      )}
    </section>
  )
}
