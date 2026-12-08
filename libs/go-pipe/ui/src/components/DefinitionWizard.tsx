import { useMemo, useRef, useState, type ChangeEvent } from 'react'
import {
  AlertCircle, ChevronLeft, ChevronRight, Code2, FileUp,
  Loader2, Plus, Save, Trash2,
} from 'lucide-react'
import { api, describeApiError, type Pipe } from '../api/client'
import {
  defaultModel, fromDefinition, toDefinition, FIELD_TYPES, TRANSFORMS,
  type FormModel, type MapRow, type SchemaRow,
} from '../definitions/model'

interface Props {
  mode: 'create' | 'edit'
  pipeId?: string
  initial?: any
  onSaved: (pipe: Pipe) => void
  onCancel: () => void
}

const STEPS = ['Identity', 'Source', 'Auth & Pull', 'Schema', 'Mapping', 'Policy', 'Review']

interface FieldProps {
  label: string
  value: string
  onChange: (v: string) => void
  placeholder?: string
  type?: string
  help?: string
}
function Field({ label, value, onChange, placeholder, type = 'text', help }: FieldProps) {
  return (
    <label className="wz-field">
      <span>{label}</span>
      <input type={type} value={value} placeholder={placeholder} onChange={(e) => onChange(e.target.value)} />
      {help && <small>{help}</small>}
    </label>
  )
}

interface SelectProps {
  label: string
  value: string
  onChange: (v: string) => void
  options: string[]
  help?: string
}
function Select({ label, value, onChange, options, help }: SelectProps) {
  return (
    <label className="wz-field">
      <span>{label}</span>
      <select value={value} onChange={(e) => onChange(e.target.value)}>
        {options.map((o) => <option key={o} value={o}>{o === '' ? '— none —' : o}</option>)}
      </select>
      {help && <small>{help}</small>}
    </label>
  )
}

function Check({ label, checked, onChange }: { label: string; checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <label className="wz-check">
      <input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} />
      <span>{label}</span>
    </label>
  )
}

export default function DefinitionWizard({ mode, pipeId, initial, onSaved, onCancel }: Props) {
  const [m, setM] = useState<FormModel>(() => (initial ? fromDefinition(initial) : defaultModel()))
  const [step, setStep] = useState(0)
  const [view, setView] = useState<'form' | 'json'>('form')
  const [jsonText, setJsonText] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const fileRef = useRef<HTMLInputElement | null>(null)

  const set = (patch: Partial<FormModel>) => setM((prev) => ({ ...prev, ...patch }))

  const preview = useMemo(() => JSON.stringify(toDefinition(m), null, 2), [m])

  function stepValid(): string | null {
    if (step === 0 && !m.name.trim()) return 'A pipe name is required.'
    if (step === 1) {
      if (m.sourceType === 'rest' && !m.baseUrl.trim()) return 'REST needs a base URL.'
      if (m.sourceType === 'db' && !m.dsnRef.trim() && !m.host.trim()) return 'DB needs a DSN ref or host.'
      if (m.sourceType === 'csv' && !m.path.trim() && (!m.bucket.trim() || !m.objectKey.trim()))
        return 'CSV needs a local path or bucket + key.'
    }
    if (step === 2) {
      if (m.sourceType === 'rest') {
        if (!m.resource.trim()) return 'REST needs a pull resource.'
        if (!m.authType) return 'Choose an auth type.'
        if (['basic', 'bearer', 'apikey', 'hmac'].includes(m.authType) && !m.authRef.trim()) return 'This auth type needs a credential ref.'
        if (m.authType === 'oauth2-client-credentials' && (!m.clientId.trim() || !m.clientSecretRef.trim() || !m.tokenUrl.trim()))
          return 'OAuth2 needs clientId, clientSecretRef and tokenUrl.'
        if (m.authType === 'mtls' && (!m.certRef.trim() || !m.keyRef.trim())) return 'mTLS needs certRef and keyRef.'
      }
      if (m.sourceType === 'db' && !m.query.trim() && !m.table.trim()) return 'DB needs a query or table.'
    }
    if (step === 3 && m.schema.length === 0) return 'Add at least one schema field.'
    if (step === 3 && m.schema.some((f) => !f.name.trim())) return 'Every schema field needs a name.'
    if (step === 4) {
      if (!m.targetTable.trim()) return 'A landing table is required.'
      if (!m.identityRemote.trim() || !m.identityLocal.trim()) return 'Identity remote and local are required.'
      if (m.mapping.length === 0) return 'Add at least one field mapping.'
      if (m.mapping.some((f) => !f.remote.trim() || !f.local.trim())) return 'Every mapping needs remote and local names.'
    }
    return null
  }

  function next() {
    const problem = stepValid()
    if (problem) { setError(problem); return }
    setError(null)
    setStep((s) => Math.min(s + 1, STEPS.length - 1))
  }

  function toJson() {
    setJsonText(JSON.stringify(toDefinition(m), null, 2))
    setError(null)
    setView('json')
  }

  function toForm() {
    try {
      setM(fromDefinition(JSON.parse(jsonText)))
      setError(null)
      setView('form')
    } catch (e) {
      setError('Invalid JSON — fix it before returning to the form.')
    }
  }

  function onFile(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0]
    if (!file) return
    file.text()
      .then((text) => { setJsonText(text); setError(null) })
      .catch((e: unknown) => setError(describeApiError(e)))
      .finally(() => { event.target.value = '' })
  }

  async function save() {
    const payload = view === 'json' ? jsonText : preview
    setBusy(true)
    setError(null)
    try {
      const pipe = mode === 'create'
        ? await api.upload(payload)
        : await api.updateDefinition(pipeId!, payload)
      onSaved(pipe)
    } catch (e) {
      setError(describeApiError(e))
    } finally {
      setBusy(false)
    }
  }

  const setSchema = (i: number, patch: Partial<SchemaRow>) =>
    setM((p) => ({ ...p, schema: p.schema.map((row, idx) => (idx === i ? { ...row, ...patch } : row)) }))
  const setMap = (i: number, patch: Partial<MapRow>) =>
    setM((p) => ({ ...p, mapping: p.mapping.map((row, idx) => (idx === i ? { ...row, ...patch } : row)) }))

  return (
    <section>
      <div className="wz-header">
        <div>
          <h2>{mode === 'create' ? 'New pipe' : 'Edit definition'}</h2>
          <p className="muted">Answer a few questions; the form adapts to your choices.</p>
        </div>
        <div className="row">
          <button type="button" className="btn-sm" onClick={() => fileRef.current?.click()}>
            <FileUp size={13} /><span>Upload file</span>
          </button>
          <input ref={fileRef} type="file" accept=".yaml,.yml,.json,text/plain,application/json" hidden onChange={onFile} />
          <button type="button" className="btn-sm" onClick={view === 'form' ? toJson : toForm}>
            <Code2 size={13} /><span>{view === 'form' ? 'Advanced (JSON)' : 'Back to form'}</span>
          </button>
          <button type="button" className="btn-sm" onClick={onCancel}><span>Cancel</span></button>
        </div>
      </div>

      {error && <div className="error" role="alert"><AlertCircle size={15} /><div className="banner-body">{error}</div></div>}

      {view === 'json' ? (
        <div className="code-panel">
          <div className="code-panel-header"><span>definition (JSON / YAML)</span><span>server validates strictly</span></div>
          <textarea className="definition-edit" aria-label="Definition JSON" spellCheck={false} value={jsonText} onChange={(e) => setJsonText(e.target.value)} />
        </div>
      ) : (
        <>
          <nav className="wz-steps">
            {STEPS.map((label, i) => (
              <button key={label} type="button" className={i === step ? 'active' : i < step ? 'done' : ''} onClick={() => setStep(i)}>
                <span className="wz-step-num">{i + 1}</span> {label}
              </button>
            ))}
          </nav>

          <div className="wz-body">
            {step === 0 && (
              <>
                <Field label="Name" value={m.name} onChange={(v) => set({ name: v })} placeholder="customer-master" help="Unique, stable name for this pipe." />
                <Field label="Description" value={m.description} onChange={(v) => set({ description: v })} placeholder="What does this pull do?" />
              </>
            )}

            {step === 1 && (
              <>
                <Select label="Source type" value={m.sourceType} onChange={(v) => set({ sourceType: v })} options={['rest', 'db', 'csv']} />
                {m.sourceType === 'rest' && (
                  <>
                    <Field label="Base URL" value={m.baseUrl} onChange={(v) => set({ baseUrl: v })} placeholder="https://api.example.com" help="Use secret:NAME to store it in this pipe's secret store." />
                    <Field label="Allowed hosts (comma separated, optional)" value={m.allowedHosts} onChange={(v) => set({ allowedHosts: v })} placeholder="api.example.com" />
                  </>
                )}
                {m.sourceType === 'db' && (
                  <>
                    <Field label="Driver" value={m.driver} onChange={(v) => set({ driver: v })} help="Driver must be registered by the host app (e.g. sqlite3, postgres)." />
                    <Field label="DSN ref" value={m.dsnRef} onChange={(v) => set({ dsnRef: v })} placeholder="secret:DB_DSN" help="Or fill the host fields below." />
                    <div className="wz-grid">
                      <Field label="Host" value={m.host} onChange={(v) => set({ host: v })} />
                      <Field label="Port" value={m.port} onChange={(v) => set({ port: v })} />
                      <Field label="Database" value={m.dbname} onChange={(v) => set({ dbname: v })} />
                      <Field label="User" value={m.user} onChange={(v) => set({ user: v })} />
                    </div>
                    <Field label="Password ref" value={m.passRef} onChange={(v) => set({ passRef: v })} placeholder="secret:DB_PASS" />
                    <Field label="SSL mode" value={m.sslMode} onChange={(v) => set({ sslMode: v })} />
                  </>
                )}
                {m.sourceType === 'csv' && (
                  <>
                    <Field label="Bucket" value={m.bucket} onChange={(v) => set({ bucket: v })} placeholder="uploads" />
                    <Field label="Object key" value={m.objectKey} onChange={(v) => set({ objectKey: v })} placeholder="customers.csv" />
                    <Field label="Or local path (dev)" value={m.path} onChange={(v) => set({ path: v })} placeholder="/tmp/customers.csv" />
                    <div className="wz-grid">
                      <Field label="Delimiter" value={m.delimiter} onChange={(v) => set({ delimiter: v })} />
                      <Field label="Encoding" value={m.encoding} onChange={(v) => set({ encoding: v })} placeholder="utf-8" />
                    </div>
                    <Check label="First row is a header" checked={m.hasHeader} onChange={(v) => set({ hasHeader: v })} />
                  </>
                )}
              </>
            )}

            {step === 2 && (
              <>
                {m.sourceType === 'rest' && (
                  <>
                    <Select label="Auth type" value={m.authType} onChange={(v) => set({ authType: v })}
                      options={['apikey', 'bearer', 'basic', 'oauth2-client-credentials', 'hmac', 'mtls']} />
                    {['apikey', 'bearer', 'basic', 'hmac'].includes(m.authType) && (
                      <Field label="Credential ref" value={m.authRef} onChange={(v) => set({ authRef: v })} placeholder="secret:API_KEY" />
                    )}
                    {m.authType === 'basic' && (
                      <Field label="Username (or secret:NAME)" value={m.username} onChange={(v) => set({ username: v })} placeholder="demo-user" />
                    )}
                    {m.authType === 'apikey' && (
                      <Field label="Header" value={m.header} onChange={(v) => set({ header: v })} placeholder="X-API-Key" />
                    )}
                    {m.authType === 'oauth2-client-credentials' && (
                      <>
                        <Field label="Client ID" value={m.clientId} onChange={(v) => set({ clientId: v })} />
                        <Field label="Client secret ref" value={m.clientSecretRef} onChange={(v) => set({ clientSecretRef: v })} placeholder="secret:CLIENT_SECRET" />
                        <Field label="Token URL" value={m.tokenUrl} onChange={(v) => set({ tokenUrl: v })} />
                        <Field label="Scope" value={m.scope} onChange={(v) => set({ scope: v })} />
                      </>
                    )}
                    {m.authType === 'hmac' && (
                      <>
                        <Field label="Algorithm" value={m.algorithm} onChange={(v) => set({ algorithm: v })} />
                        <Field label="Signature header" value={m.signHeader} onChange={(v) => set({ signHeader: v })} />
                      </>
                    )}
                    {m.authType === 'mtls' && (
                      <>
                        <Field label="Cert ref" value={m.certRef} onChange={(v) => set({ certRef: v })} placeholder="secret:CERT" />
                        <Field label="Key ref" value={m.keyRef} onChange={(v) => set({ keyRef: v })} placeholder="secret:KEY" />
                        <Field label="CA ref" value={m.caRef} onChange={(v) => set({ caRef: v })} placeholder="secret:CA" />
                      </>
                    )}
                    <Field label="Resource path" value={m.resource} onChange={(v) => set({ resource: v })} placeholder="/v1/customers" />
                  </>
                )}
                {m.sourceType === 'db' && (
                  <>
                    <Field label="SQL query" value={m.query} onChange={(v) => set({ query: v })} placeholder="SELECT id, name FROM customers" help="Or use the table field below." />
                    <Field label="Table" value={m.table} onChange={(v) => set({ table: v })} placeholder="customers" />
                  </>
                )}
                {(m.sourceType === 'rest' || m.sourceType === 'db') && (
                  <>
                    <Select label="Pagination" value={m.pagination} onChange={(v) => set({ pagination: v })} options={['none', 'offset', 'page', 'cursor']} />
                    {m.pagination === 'cursor' && (
                      <div className="wz-grid">
                        <Field label="Cursor header" value={m.cursorHeader} onChange={(v) => set({ cursorHeader: v })} />
                        <Field label="Cursor field" value={m.cursorField} onChange={(v) => set({ cursorField: v })} />
                      </div>
                    )}
                    <Field label="Page size" value={m.pageSize} onChange={(v) => set({ pageSize: v })} />
                  </>
                )}
              </>
            )}

            {step === 3 && (
              <>
                <p className="muted">Describe the remote fields. Exactly one field should be the natural key.</p>
                {m.schema.map((f, i) => (
                  <div className="wz-row" key={i}>
                    <Field label="Name" value={f.name} onChange={(v) => setSchema(i, { name: v })} />
                    <Select label="Type" value={f.type} onChange={(v) => setSchema(i, { type: v })} options={FIELD_TYPES} />
                    <Field label="Key" value={f.key} onChange={(v) => setSchema(i, { key: v })} placeholder="natural" />
                    <Field label="Scale" value={f.scale} onChange={(v) => setSchema(i, { scale: v })} />
                    <Field label="Values (enum, comma)" value={f.values} onChange={(v) => setSchema(i, { values: v })} />
                    <Field label="Format" value={f.format} onChange={(v) => setSchema(i, { format: v })} placeholder="RFC3339" />
                    <Check label="Required" checked={f.required} onChange={(v) => setSchema(i, { required: v })} />
                    <button type="button" className="btn-icon" title="Remove field" onClick={() => setM((p) => ({ ...p, schema: p.schema.filter((_, idx) => idx !== i) }))}><Trash2 size={14} /></button>
                  </div>
                ))}
                <button type="button" className="btn-sm" onClick={() => setM((p) => ({ ...p, schema: [...p.schema, { name: '', type: 'string', required: false, key: '', precision: '', scale: '', values: '', format: '' }] }))}>
                  <Plus size={13} /><span>Add schema field</span>
                </button>
              </>
            )}

            {step === 4 && (
              <>
                <Field label="Landing table" value={m.targetTable} onChange={(v) => set({ targetTable: v })} placeholder="stg_customers" />
                <div className="wz-grid">
                  <Field label="Identity remote" value={m.identityRemote} onChange={(v) => set({ identityRemote: v })} />
                  <Field label="Identity local" value={m.identityLocal} onChange={(v) => set({ identityLocal: v })} />
                </div>
                <Check label="Reject unmapped remote fields" checked={m.strictUnknownFields} onChange={(v) => set({ strictUnknownFields: v })} />
                {m.mapping.map((f, i) => (
                  <div className="wz-row" key={i}>
                    <Field label="Remote" value={f.remote} onChange={(v) => setMap(i, { remote: v })} />
                    <Field label="Local" value={f.local} onChange={(v) => setMap(i, { local: v })} />
                    <Select label="Type" value={f.type} onChange={(v) => setMap(i, { type: v })} options={FIELD_TYPES} />
                    <Select label="Transform" value={f.transform} onChange={(v) => setMap(i, { transform: v })} options={TRANSFORMS} />
                    <button type="button" className="btn-icon" title="Remove mapping" onClick={() => setM((p) => ({ ...p, mapping: p.mapping.filter((_, idx) => idx !== i) }))}><Trash2 size={14} /></button>
                  </div>
                ))}
                <button type="button" className="btn-sm" onClick={() => setM((p) => ({ ...p, mapping: [...p.mapping, { remote: '', local: '', type: 'string', transform: '' }] }))}>
                  <Plus size={13} /><span>Add field mapping</span>
                </button>
              </>
            )}

            {step === 5 && (
              <>
                <Check label="Encrypt fields at rest (AES-GCM)" checked={m.encryptionOn} onChange={(v) => set({ encryptionOn: v })} />
                {m.encryptionOn && (
                  <>
                    <Field label="Encryption key ref" value={m.encryptionKeyRef} onChange={(v) => set({ encryptionKeyRef: v })} placeholder="secret:FIELD_KEY" />
                    <Field label="Columns to encrypt (comma separated)" value={m.encryptionFields} onChange={(v) => set({ encryptionFields: v })} placeholder="balance_cents, name" />
                  </>
                )}
                <Check label="Audit record-level successes" checked={m.recordLevelSuccess} onChange={(v) => set({ recordLevelSuccess: v })} />
                <Select label="Hash identifiers" value={m.hashIdentifiers} onChange={(v) => set({ hashIdentifiers: v as FormModel['hashIdentifiers'] })}
                  options={['', 'true', 'false']} help="Unset means ON (default). Explicit false stores plaintext ids." />
                {m.hashIdentifiers !== 'false' && (
                  <Field label="Hash key ref (optional)" value={m.hashKeyRef} onChange={(v) => set({ hashKeyRef: v })} placeholder="secret:HASH_KEY" />
                )}
                <div className="wz-grid">
                  <Field label="Max attempts" value={m.retryMaxAttempts} onChange={(v) => set({ retryMaxAttempts: v })} />
                  <Select label="Backoff" value={m.retryBackoff} onChange={(v) => set({ retryBackoff: v })} options={['exponential', 'linear', 'fixed']} />
                </div>
              </>
            )}

            {step === 6 && (
              <>
                <p className="muted">Review the generated definition. The server validates strictly on save.</p>
                <pre className="definition wz-preview">{preview}</pre>
              </>
            )}
          </div>

          <div className="wz-actions">
            <button type="button" className="btn-sm" disabled={step === 0} onClick={() => { setError(null); setStep((s) => s - 1) }}>
              <ChevronLeft size={13} /><span>Back</span>
            </button>
            {step < STEPS.length - 1 ? (
              <button type="button" className="btn-lg" onClick={next}>
                <span>Next: {STEPS[step + 1]}</span><ChevronRight size={14} />
              </button>
            ) : (
              <button type="button" className="btn-lg primary" disabled={busy} onClick={save}>
                {busy ? <Loader2 size={14} className="spin" /> : <Save size={14} />}
                <span>{busy ? 'Saving…' : mode === 'create' ? 'Create pipe' : 'Save changes'}</span>
              </button>
            )}
          </div>
        </>
      )}

      {view === 'json' && (
        <div className="wz-actions">
          <button type="button" className="btn-lg primary" disabled={busy || !jsonText.trim()} onClick={save}>
            {busy ? <Loader2 size={14} className="spin" /> : <Save size={14} />}
            <span>{busy ? 'Saving…' : mode === 'create' ? 'Create pipe' : 'Save changes'}</span>
          </button>
        </div>
      )}
    </section>
  )
}
