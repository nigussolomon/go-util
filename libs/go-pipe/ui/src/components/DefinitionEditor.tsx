import { useRef, useState, type ChangeEvent } from 'react'
import { AlertCircle, FileUp, Loader2, RotateCcw, Upload, X } from 'lucide-react'
import { api, describeApiError, type Pipe } from '../api/client'
import exampleYaml from '../../../example/pipe.example.yaml?raw'

interface Props {
  onRegistered: (pipe: Pipe) => void
  onCancel: () => void
}

export default function DefinitionEditor({ onRegistered, onCancel }: Props) {
  const [text, setText] = useState(exampleYaml)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const fileInputRef = useRef<HTMLInputElement | null>(null)

  async function submit() {
    setBusy(true)
    setError(null)
    try {
      onRegistered(await api.upload(text))
    } catch (err) {
      setError(describeApiError(err))
    } finally {
      setBusy(false)
    }
  }

  function onFileSelected(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0]
    if (!file) return
    file.text()
      .then((content) => {
        setText(content)
        setError(null)
      })
      .catch((err: unknown) => setError(describeApiError(err)))
      .finally(() => {
        event.target.value = ''
      })
  }

  return (
    <section>
      <div className="page-header">
        <h1 className="page-title">New pipe</h1>
        <button type="button" className="secondary" onClick={onCancel}>
          <X size={14} />
          <span>Cancel</span>
        </button>
      </div>
      <p>
        YAML (primary) or JSON. Credentials are secret refs only — never inline secrets.
        The server validates strictly before registering; new pipes are disabled until enabled.
      </p>

      <div className="card">
        <div className="toolbar" style={{ marginBottom: '10px' }}>
          <span className="mono muted" style={{ fontSize: '12px' }}>pipe definition</span>
          <div className="row">
            <input
              ref={fileInputRef}
              type="file"
              accept=".yaml,.yml,.json,text/yaml,application/json,text/plain"
              style={{ display: 'none' }}
              onChange={onFileSelected}
            />
            <button
              type="button"
              className="secondary btn-sm"
              onClick={() => fileInputRef.current?.click()}
            >
              <FileUp size={13} />
              <span>Load file</span>
            </button>
            <button
              type="button"
              className="secondary btn-sm"
              onClick={() => { setText(exampleYaml); setError(null) }}
            >
              <RotateCcw size={13} />
              <span>Reset to example</span>
            </button>
          </div>
        </div>

        <textarea
          aria-label="Pipe definition"
          spellCheck={false}
          value={text}
          onChange={(e) => setText(e.target.value)}
          rows={22}
        />

        {error && (
          <div className="error" role="alert" style={{ marginTop: '12px', marginBottom: 0 }}>
            <AlertCircle size={15} />
            <div className="banner-body">{error}</div>
          </div>
        )}

        <div className="row" style={{ marginTop: '14px' }}>
          <button type="button" className="primary" disabled={busy || text.trim() === ''} onClick={submit}>
            {busy ? <Loader2 size={14} className="spin" /> : <Upload size={14} />}
            <span>{busy ? 'Uploading…' : 'Upload & validate'}</span>
          </button>
          <button type="button" className="btn-ghost" onClick={onCancel}>
            Cancel
          </button>
        </div>
      </div>
    </section>
  )
}
