import { useCallback, useEffect, useState, type FormEvent } from 'react'
import {
  AlertCircle, Check, Copy, Eye, EyeOff, KeyRound, Loader2, Plus, Trash2, X,
} from 'lucide-react'
import { api, describeApiError } from '../api/client'
import { useToast } from './Toast'

interface Props {
  pipeId: string
}

export default function Secrets({ pipeId }: Props) {
  const { notify } = useToast()
  const [keys, setKeys] = useState<string[]>([])
  const [keyName, setKeyName] = useState('')
  const [value, setValue] = useState('')
  const [showValue, setShowValue] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [copiedKey, setCopiedKey] = useState<string | null>(null)
  const [confirmDelete, setConfirmDelete] = useState<string | null>(null)
  const [deletingKey, setDeletingKey] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const load = useCallback(() => {
    api.listSecrets(pipeId)
      .then((res) => setKeys(res.secrets))
      .catch((err: unknown) => setError(describeApiError(err)))
  }, [pipeId])

  useEffect(() => {
    setConfirmDelete(null)
    load()
  }, [load])

  async function save(event: FormEvent) {
    event.preventDefault()
    if (!keyName.trim() || !value) return
    setBusy(true)
    setError(null)
    const trimmed = keyName.trim()
    try {
      await api.setSecret(pipeId, trimmed, value)
      setKeyName('')
      setValue('')
      setShowValue(false)
      notify(`Saved secret:${trimmed}`, 'success')
      load()
    } catch (err) {
      setError(describeApiError(err))
    } finally {
      setBusy(false)
    }
  }

  async function remove(name: string) {
    setDeletingKey(name)
    setError(null)
    try {
      await api.deleteSecret(pipeId, name)
      setConfirmDelete(null)
      notify(`Deleted secret:${name}`, 'info')
      load()
    } catch (err) {
      setError(describeApiError(err))
    } finally {
      setDeletingKey(null)
    }
  }

  async function copyRef(name: string) {
    try {
      await navigator.clipboard.writeText(`secret:${name}`)
      setCopiedKey(name)
      notify(`Copied secret:${name}`, 'success')
      window.setTimeout(() => setCopiedKey((prev) => (prev === name ? null : prev)), 1600)
    } catch {
      notify('Clipboard unavailable', 'error')
    }
  }

  return (
    <section>
      <h2>Secrets</h2>
      <p className="card-desc">
        Stored encrypted in the durable control plane and scoped to this pipe. Reference secrets in your
        definition as <code>secret:NAME</code> — values are write-only and never displayed again.
      </p>

      {error && (
        <div className="banner error" role="alert">
          <AlertCircle size={15} />
          <div className="banner-body">{error}</div>
          <button
            type="button"
            className="btn-ghost btn-icon btn-sm"
            aria-label="Dismiss"
            onClick={() => setError(null)}
          >
            <X size={13} />
          </button>
        </div>
      )}

      <div className="card">
        <div className="card-header">
          <h3>Add or update secret</h3>
        </div>
        <form className="secret-form" onSubmit={save}>
          <div className="field">
            <label htmlFor="secret-name">Secret name</label>
            <input
              id="secret-name"
              placeholder="API_TOKEN"
              value={keyName}
              onChange={(e) => setKeyName(e.target.value)}
              autoComplete="off"
            />
          </div>
          <div className="field">
            <label htmlFor="secret-value">Secret value</label>
            <div className="input-wrap has-trailing">
              <input
                id="secret-value"
                type={showValue ? 'text' : 'password'}
                placeholder="Paste secret value"
                value={value}
                onChange={(e) => setValue(e.target.value)}
                autoComplete="new-password"
              />
              <div className="input-trailing">
                <button
                  type="button"
                  className="btn-ghost btn-icon btn-sm"
                  onClick={() => setShowValue((prev) => !prev)}
                  aria-label={showValue ? 'Hide secret value' : 'Show secret value'}
                >
                  {showValue ? <EyeOff size={14} /> : <Eye size={14} />}
                </button>
              </div>
            </div>
          </div>
          <button
            type="submit"
            className="primary"
            disabled={busy || !keyName.trim() || !value}
          >
            {busy ? <Loader2 size={14} className="spin" /> : <Plus size={14} />}
            <span>{busy ? 'Saving…' : 'Save secret'}</span>
          </button>
        </form>
      </div>

      <h3>Configured keys</h3>
      {keys.length === 0 ? (
        <div className="empty-state">
          <div className="empty-icon">
            <KeyRound size={18} />
          </div>
          <h3>No secrets stored</h3>
          <p>Add a secret above to reference it in your pipe definition.</p>
        </div>
      ) : (
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                <th>Reference</th>
                <th className="col-actions">Actions</th>
              </tr>
            </thead>
            <tbody>
              {keys.map((name) => (
                <tr key={name}>
                  <td>
                    <span className="secret-key-cell">
                      <code>secret:{name}</code>
                      <button
                        type="button"
                        className="btn-ghost btn-icon btn-sm"
                        onClick={() => copyRef(name)}
                        title={`Copy secret:${name}`}
                        aria-label={`Copy secret:${name}`}
                      >
                        {copiedKey === name ? <Check size={13} /> : <Copy size={13} />}
                      </button>
                    </span>
                  </td>
                  <td className="col-actions">
                    {confirmDelete === name ? (
                      <div className="row" style={{ justifyContent: 'flex-end' }}>
                        <button
                          type="button"
                          className="btn-danger-solid btn-sm"
                          disabled={deletingKey === name}
                          onClick={() => remove(name)}
                        >
                          {deletingKey === name && <Loader2 size={12} className="spin" />}
                          <span>Confirm delete</span>
                        </button>
                        <button
                          type="button"
                          className="btn-ghost btn-sm"
                          disabled={deletingKey === name}
                          onClick={() => setConfirmDelete(null)}
                        >
                          Cancel
                        </button>
                      </div>
                    ) : (
                      <button
                        type="button"
                        className="btn-danger btn-sm"
                        onClick={() => setConfirmDelete(name)}
                      >
                        <Trash2 size={13} />
                        <span>Delete</span>
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
}
