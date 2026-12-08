import { useEffect, useState } from 'react'
import { AlertCircle, Check, Copy, Loader2, Pencil } from 'lucide-react'
import { api, describeApiError, type Pipe } from '../api/client'
import DefinitionWizard from './DefinitionWizard'

interface Props {
  pipeId: string
  onUpdated?: (pipe: Pipe) => void
}

export default function DefinitionView({ pipeId, onUpdated }: Props) {
  const [def, setDef] = useState<any>(null)
  const [text, setText] = useState('')
  const [loading, setLoading] = useState(true)
  const [editing, setEditing] = useState(false)
  const [copied, setCopied] = useState(false)
  const [error, setError] = useState<string | null>(null)

  function load() {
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
  }

  useEffect(() => load(), [pipeId])

  async function copyJson() {
    if (!text) return
    try {
      await navigator.clipboard.writeText(text)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1800)
    } catch {
      // Clipboard API may be unavailable in insecure contexts.
    }
  }

  if (editing) {
    return (
      <DefinitionWizard
        mode="edit"
        pipeId={pipeId}
        initial={def}
        onSaved={(pipe) => {
          onUpdated?.(pipe)
          setEditing(false)
          load()
        }}
        onCancel={() => setEditing(false)}
      />
    )
  }

  return (
    <section>
      <div className="section-header">
        <h2>Definition</h2>
        {!loading && !error && (
          <button type="button" className="btn-sm" onClick={() => setEditing(true)}>
            <Pencil size={13} /><span>Edit</span>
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
      )}
    </section>
  )
}
