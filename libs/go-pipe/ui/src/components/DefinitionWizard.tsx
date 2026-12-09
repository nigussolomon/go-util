import { useId, useMemo, useRef, useState, type ChangeEvent } from 'react'
import {
  AlertCircle, ArrowDown, ArrowRight, ArrowUp, Check, CheckCircle2, ChevronDown, ChevronLeft,
  ChevronRight, Code2, Copy, Database, FileSpreadsheet, FileUp, Filter, Globe, Key,
  Loader2, Lock, Plus, RefreshCw, Save, Shield, SlidersHorizontal, Sparkles,
  Trash2, X,
} from 'lucide-react'
import { api, describeApiError, type Pipe, type ProjectInfo } from '../api/client'
import Dropdown from './Dropdown'
import { useToast } from './Toast'
import {
  AGGREGATE_OPS, ANONYMIZE_STRATEGIES, defaultModel, defaultStage, FIELD_TYPES,
  applyStream, captureStream, fromDefinition, GENERALIZE_BUCKETS, splitList, STAGE_TYPES,
  templateModel, toDefinition, TRANSFORM_SUGGESTIONS, validateModel,
  type AggregateRow, type AnonymizeFieldRow, type FormModel, type MapRow, type PerStreamFields,
  type SchemaRow, type StageRow,
} from '../definitions/model'

interface Props {
  mode: 'create' | 'edit'
  pipeId?: string
  initial?: any
  projects?: ProjectInfo[]
  currentProjectId?: string
  onSaved: (pipe: Pipe) => void
  onCancel: () => void
}

const STEPS = [
  { label: 'Source & Connection', short: 'Source' },
  { label: 'Fields & Mapping', short: 'Fields' },
  { label: 'Preprocessing', short: 'Stages', optional: true },
  { label: 'Security & Policies', short: 'Policies', optional: true },
  { label: 'Review & Save', short: 'Review' },
]

const STAGE_DESCRIPTIONS: Record<string, string> = {
  filter: 'Keep only records matching a boolean expression (e.g. status == "active").',
  anonymize: 'Hash, mask, generalize, tokenize, or suppress sensitive PII fields.',
  dedupe: 'Remove duplicate records by key fields, keeping first or last.',
  sort: 'Sort records by one or more fields ascending or descending.',
  derive: 'Compute a new field from an expression (available to later stages & mapping).',
  group: 'Group records by key fields and compute aggregates (count, sum, avg, etc.).',
  select: 'Keep only the listed fields and drop all others.',
}

interface FieldProps {
  label: string
  value: string
  onChange: (v: string) => void
  placeholder?: string
  type?: string
  help?: string
  secretHint?: boolean
}

function Field({ label, value, onChange, placeholder, type = 'text', help, secretHint }: FieldProps) {
  return (
    <label className="field">
      <span className="field-label" style={{ display: 'flex', alignItems: 'center', gap: '6px' }}>
        <span>{label}</span>
        {secretHint && <span className="secret-pill">secret ref</span>}
      </span>
      <input
        type={type}
        value={value}
        placeholder={placeholder}
        onChange={(e) => onChange(e.target.value)}
      />
      {help && <small className="field-help">{help}</small>}
    </label>
  )
}

function Select({
  label, value, onChange, options, help, ariaLabel,
}: {
  label?: string
  value: string
  onChange: (v: string) => void
  options: string[]
  help?: string
  ariaLabel?: string
}) {
  return <Dropdown label={label} ariaLabel={ariaLabel} value={value} onChange={onChange} options={options} help={help} />
}

function CheckBox({ label, checked, onChange }: { label: string; checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <label className="wz-check">
      <input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} />
      <span>{label}</span>
    </label>
  )
}

export default function DefinitionWizard({
  mode, pipeId, initial, projects = [], currentProjectId = '', onSaved, onCancel,
}: Props) {
  const { notify } = useToast()
  const transformListId = useId()
  const [m, setM] = useState<FormModel>(() => (initial ? fromDefinition(initial) : defaultModel()))
  const [step, setStep] = useState(0)
  const [view, setView] = useState<'form' | 'json'>('form')
  const [jsonText, setJsonText] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [showAdvanced, setShowAdvanced] = useState(false)
  const [showReviewJson, setShowReviewJson] = useState(false)
  const [expandedRow, setExpandedRow] = useState<number | null>(null)
  const [copiedPreview, setCopiedPreview] = useState(false)
  const [projectId, setProjectId] = useState(currentProjectId)

  // Every field edit also updates the active stream's snapshot, so switching
  // streams (or saving) never loses another stream's configuration.
  const set = (patch: Partial<FormModel>) => setM((prev) => {
    const next = { ...prev, ...patch }
    if (prev.multiStream && prev.streams.length > 0) {
      const streams = [...prev.streams]
      streams[prev.activeStream] = captureStream(next)
      next.streams = streams
    }
    return next
  })

  function selectStream(index: number) {
    setM((prev) => {
      if (index === prev.activeStream) return prev
      const streams = [...prev.streams]
      streams[prev.activeStream] = captureStream(prev)
      return applyStream({ ...prev, streams, activeStream: index }, streams[index])
    })
    setError(null)
  }

  function addStream() {
    setM((prev) => {
      const current = captureStream(prev)
      const n = prev.streams.length + 1
      const fresh: PerStreamFields = {
        ...current,
        streamName: `stream_${n}`,
        targetTable: `${prev.targetTable || 'stg'}_${n}`,
        schema: current.schema.map((f) => ({ ...f })),
        mapping: current.mapping.map((f) => ({ ...f })),
        stages: current.stages.map((s) => ({ ...s })),
      }
      const streams = prev.multiStream ? [...prev.streams] : []
      if (prev.multiStream) streams[prev.activeStream] = current
      else streams.push(current)
      streams.push(fresh)
      return applyStream(
        { ...prev, multiStream: true, streams, activeStream: streams.length - 1 },
        fresh,
      )
    })
  }

  function removeStream(index: number) {
    setM((prev) => {
      const fresh = [...prev.streams]
      fresh[prev.activeStream] = captureStream(prev)
      const streams = fresh.filter((_, i) => i !== index)
      if (streams.length === 0) return { ...prev, multiStream: false, streams: [], activeStream: 0 }
      const active = Math.min(prev.activeStream, streams.length - 1)
      return applyStream({ ...prev, streams, activeStream: active }, streams[active])
    })
  }

  function addPseudonym() {
    set({ pseudonym: [...m.pseudonym, { name: '', keyRef: 'secret:ANON_KEY', fields: [] }] })
  }

  // Mode toggles for DB & CSV so mutually exclusive fields don't clutter the screen.
  const [dbConnMode, setDbConnMode] = useState<'dsn' | 'params'>(() =>
    initial && !fromDefinition(initial).dsnRef && fromDefinition(initial).host ? 'params' : 'dsn',
  )
  const [dbPullMode, setDbPullMode] = useState<'table' | 'query'>(() =>
    initial && fromDefinition(initial).query ? 'query' : 'table',
  )
  const [csvMode, setCsvMode] = useState<'s3' | 'local'>(() =>
    initial && fromDefinition(initial).path && !fromDefinition(initial).bucket ? 'local' : 's3',
  )

  const fileRef = useRef<HTMLInputElement | null>(null)

  const preview = useMemo(() => JSON.stringify(toDefinition(m), null, 2), [m])
  const reviewKey = useMemo(() => {
    if (m.identityRemote.trim()) return m.identityRemote
    const group = m.stages.find((st) => st.type === 'group')
    if (!group) return ''
    return splitList(group.by)
      .map((key) => m.mapping.find((mp) => mp.remote === key)?.local || key)
      .join(', ')
  }, [m.identityRemote, m.stages, m.mapping])

  // The guided fields always describe the active stream, so validation applies
  // normally whether the pipe has one source or several.
  const issues = useMemo(() => validateModel(m), [m])

  const issuesByStep = useMemo(() => {
    const map: Record<number, string[]> = { 0: [], 1: [], 2: [], 3: [] }
    for (const iss of issues) map[iss.step].push(iss.message)
    return map
  }, [issues])

  // Find extra mappings that don't correspond 1:1 with a schema field (e.g. multi-field coalesce).
  const schemaNames = useMemo(() => new Set(m.schema.map((s) => s.name).filter(Boolean)), [m.schema])
  const extraMappings = useMemo(
    () => m.mapping
      .map((row, idx) => ({ row, idx }))
      .filter(({ row }) => !row.remote.trim() || !schemaNames.has(row.remote)),
    [m.mapping, schemaNames],
  )

  const mappedColumns = useMemo(
    () => m.mapping.map((r) => r.local.trim()).filter(Boolean),
    [m.mapping],
  )
  const encryptedSet = useMemo(() => new Set(splitList(m.encryptionFields)), [m.encryptionFields])

  function applyTemplate(kind: 'rest' | 'db' | 'csv') {
    const next = templateModel(kind)
    setM(next)
    setDbConnMode('dsn')
    setDbPullMode('table')
    setCsvMode('s3')
    setError(null)
    notify(`Loaded ${kind.toUpperCase()} starter template`, 'success')
  }

  // Unified field row helpers: keep schema[] and mapping[] seamlessly synchronized.
  function findMappingIndex(remoteName: string): number {
    if (!remoteName) return -1
    return m.mapping.findIndex((mp) => mp.remote === remoteName)
  }

  function addCustomMapping() {
    setM((prev) => ({
      ...prev,
      mapping: [...prev.mapping, { remote: '', local: '', type: 'string', transform: '' }],
    }))
  }

  function removeMapping(idx: number) {
    setM((prev) => ({ ...prev, mapping: prev.mapping.filter((_, i) => i !== idx) }))
  }

  function addFieldRow() {
    setM((prev) => {
      const isFirst = prev.schema.length === 0
      const nextSchema: SchemaRow = {
        name: '',
        type: 'string',
        required: isFirst,
        key: isFirst ? 'natural' : '',
        precision: '',
        scale: '',
        values: '',
        format: '',
      }
      const nextMap: MapRow = { remote: '', local: '', type: 'string', transform: '' }
      return {
        ...prev,
        schema: [...prev.schema, nextSchema],
        mapping: [...prev.mapping, nextMap],
      }
    })
  }

  function removeFieldRow(schemaIdx: number) {
    setM((prev) => {
      const target = prev.schema[schemaIdx]
      const nextSchema = prev.schema.filter((_, i) => i !== schemaIdx)
      const nextMapping = prev.mapping.filter((mp) => mp.remote !== target.name)
      let identityRemote = prev.identityRemote
      let identityLocal = prev.identityLocal
      if (target.key === 'natural') {
        identityRemote = ''
        identityLocal = ''
      }
      return { ...prev, schema: nextSchema, mapping: nextMapping, identityRemote, identityLocal }
    })
    if (expandedRow === schemaIdx) setExpandedRow(null)
  }

  function updateRemoteName(schemaIdx: number, newName: string) {
    setM((prev) => {
      const old = prev.schema[schemaIdx]
      const nextSchema = prev.schema.map((row, i) => (i === schemaIdx ? { ...row, name: newName } : row))
      let mapFound = false
      const nextMapping = prev.mapping.map((mp) => {
        if (!mapFound && mp.remote === old.name) {
          mapFound = true
          const localWasSynced = !mp.local || mp.local === old.name
          return { ...mp, remote: newName, local: localWasSynced ? newName : mp.local }
        }
        return mp
      })
      const isNat = old.key === 'natural'
      const syncedMap = nextMapping.find((mp) => mp.remote === newName)
      return {
        ...prev,
        schema: nextSchema,
        mapping: nextMapping,
        identityRemote: isNat ? newName : prev.identityRemote,
        identityLocal: isNat ? (syncedMap?.local || newName) : prev.identityLocal,
      }
    })
  }

  function updateRemoteType(schemaIdx: number, newType: string) {
    setM((prev) => {
      const old = prev.schema[schemaIdx]
      const nextSchema = prev.schema.map((row, i) => (i === schemaIdx ? { ...row, type: newType } : row))
      const nextMapping = prev.mapping.map((mp) => {
        if (mp.remote === old.name && (mp.type === old.type || !mp.type)) {
          return { ...mp, type: newType }
        }
        return mp
      })
      return { ...prev, schema: nextSchema, mapping: nextMapping }
    })
    if (['decimal', 'enum', 'date', 'datetime', 'time'].includes(newType)) {
      setExpandedRow(schemaIdx)
    }
  }

  function updateSchemaField(schemaIdx: number, patch: Partial<SchemaRow>) {
    setM((prev) => ({
      ...prev,
      schema: prev.schema.map((row, i) => (i === schemaIdx ? { ...row, ...patch } : row)),
    }))
  }

  function updateMappedField(schemaIdx: number, patch: Partial<MapRow>) {
    setM((prev) => {
      const sc = prev.schema[schemaIdx]
      const idx = prev.mapping.findIndex((mp) => mp.remote === sc.name)
      let nextMapping: MapRow[]
      if (idx >= 0) {
        nextMapping = prev.mapping.map((mp, i) => (i === idx ? { ...mp, ...patch } : mp))
      } else {
        nextMapping = [
          ...prev.mapping,
          { remote: sc.name, local: sc.name, type: sc.type, transform: '', ...patch },
        ]
      }
      const isNat = sc.key === 'natural'
      return {
        ...prev,
        mapping: nextMapping,
        identityLocal: isNat && patch.local !== undefined ? patch.local : prev.identityLocal,
      }
    })
  }

  function toggleMapped(schemaIdx: number, include: boolean) {
    setM((prev) => {
      const sc = prev.schema[schemaIdx]
      if (include) {
        if (prev.mapping.some((mp) => mp.remote === sc.name)) return prev
        return {
          ...prev,
          mapping: [...prev.mapping, { remote: sc.name, local: sc.name, type: sc.type, transform: '' }],
        }
      }
      return {
        ...prev,
        mapping: prev.mapping.filter((mp) => mp.remote !== sc.name),
      }
    })
  }

  function setNaturalKey(schemaIdx: number) {
    setM((prev) => {
      const target = prev.schema[schemaIdx]
      const mp = prev.mapping.find((row) => row.remote === target.name)
      return {
        ...prev,
        schema: prev.schema.map((row, i) => ({
          ...row,
          key: i === schemaIdx ? 'natural' : '',
        })),
        identityRemote: target.name,
        identityLocal: mp?.local || target.name,
      }
    })
  }

  function toggleEncryptedColumn(col: string) {
    const next = new Set(encryptedSet)
    if (next.has(col)) next.delete(col)
    else next.add(col)
    set({ encryptionFields: Array.from(next).join(', ') })
  }

  // Preprocessing stage helpers
  function addStage(type = 'filter') {
    setM((prev) => ({ ...prev, stages: [...prev.stages, defaultStage(type)] }))
  }

  function updateStage(idx: number, patch: Partial<StageRow>) {
    setM((prev) => ({
      ...prev,
      stages: prev.stages.map((s, i) => (i === idx ? { ...s, ...patch } : s)),
    }))
  }

  function changeStageType(idx: number, nextType: string) {
    setM((prev) => ({
      ...prev,
      stages: prev.stages.map((s, i) => (i === idx ? defaultStage(nextType) : s)),
    }))
  }

  function removeStage(idx: number) {
    setM((prev) => ({ ...prev, stages: prev.stages.filter((_, i) => i !== idx) }))
  }

  function moveStage(idx: number, delta: -1 | 1) {
    const target = idx + delta
    if (target < 0 || target >= m.stages.length) return
    setM((prev) => {
      const next = [...prev.stages]
      const [item] = next.splice(idx, 1)
      next.splice(target, 0, item)
      return { ...prev, stages: next }
    })
  }

  function updateAnonField(stageIdx: number, fieldIdx: number, patch: Partial<AnonymizeFieldRow>) {
    setM((prev) => ({
      ...prev,
      stages: prev.stages.map((s, i) =>
        i === stageIdx
          ? { ...s, fields: s.fields.map((f, j) => (j === fieldIdx ? { ...f, ...patch } : f)) }
          : s,
      ),
    }))
  }

  function updateAggregate(stageIdx: number, aggIdx: number, patch: Partial<AggregateRow>) {
    setM((prev) => ({
      ...prev,
      stages: prev.stages.map((s, i) =>
        i === stageIdx
          ? { ...s, aggregates: s.aggregates.map((a, j) => (j === aggIdx ? { ...a, ...patch } : a)) }
          : s,
      ),
    }))
  }

  function nextStep() {
    const stepIssues = issuesByStep[step] ?? []
    if (stepIssues.length > 0) {
      setError(stepIssues[0])
      return
    }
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
    } catch {
      setError('Invalid JSON — fix syntax errors (or save directly as YAML) before returning to the form.')
    }
  }

  function onFile(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0]
    if (!file) return
    file.text()
      .then((text) => {
        setError(null)
        try {
          const parsed = JSON.parse(text)
          setM(fromDefinition(parsed))
          setJsonText(JSON.stringify(parsed, null, 2))
          notify(`Loaded ${file.name} into wizard`, 'success')
        } catch {
          setJsonText(text)
          setView('json')
          notify(`Loaded ${file.name} into raw YAML/JSON editor`, 'info')
        }
      })
      .catch((e: unknown) => setError(describeApiError(e)))
      .finally(() => { event.target.value = '' })
  }

  async function copyPreview() {
    try {
      await navigator.clipboard.writeText(preview)
      setCopiedPreview(true)
      notify('Definition JSON copied', 'success')
      window.setTimeout(() => setCopiedPreview(false), 1600)
    } catch {
      notify('Clipboard unavailable', 'error')
    }
  }

  async function save() {
    if (view === 'form' && issues.length > 0) {
      setError(issues[0].message)
      setStep(issues[0].step)
      return
    }
    const payload = view === 'json' ? jsonText : preview
    setBusy(true)
    setError(null)
    try {
      const pipe = mode === 'create'
        ? await api.upload(payload)
        : await api.updateDefinition(pipeId!, payload)
      const assigned = (projectId || mode === 'edit')
        ? await api.assignPipe(pipe.ID, projectId)
        : pipe
      onSaved(assigned)
    } catch (e) {
      setError(describeApiError(e))
    } finally {
      setBusy(false)
    }
  }

  const naturalField = m.schema.find((f) => f.key === 'natural')
  const sourceSummary =
    m.sourceType === 'rest'
      ? `${m.baseUrl || 'https://…'}${m.resource || ''}`
      : m.sourceType === 'db'
        ? `${m.driver || 'db'} · ${m.table || (m.query ? 'custom SQL' : 'unset')}`
        : m.path || (m.bucket && m.objectKey ? `s3://${m.bucket}/${m.objectKey}` : 'CSV file')

  return (
    <section>
      <div className="page-header">
        <div className="page-title-block">
          <h1 className="page-title">{mode === 'create' ? 'New pipe' : `Edit ${m.name || 'definition'}`}</h1>
          <p className="page-subtitle">
            {view === 'form'
              ? mode === 'edit'
                ? 'Jump to any section, adjust fields, and save immediately.'
                : 'Configure your source, map fields to a landing table, and deploy.'
              : 'Edit the raw YAML or JSON definition directly. Credentials must use secret:NAME refs.'}
          </p>
        </div>
        <div className="row">
          <button type="button" className="secondary btn-sm" onClick={() => fileRef.current?.click()}>
            <FileUp size={13} /><span>Upload file</span>
          </button>
          <input ref={fileRef} type="file" accept=".yaml,.yml,.json,text/plain,application/json" hidden onChange={onFile} />
          <button type="button" className="secondary btn-sm" onClick={view === 'form' ? toJson : toForm}>
            <Code2 size={13} /><span>{view === 'form' ? 'Raw JSON / YAML' : 'Guided form'}</span>
          </button>
          {mode === 'edit' && view === 'form' && (
            <button type="button" className="primary btn-sm" disabled={busy || issues.length > 0} onClick={save}>
              {busy ? <Loader2 size={13} className="spin" /> : <Save size={13} />}
              <span>{busy ? 'Saving…' : 'Save changes'}</span>
            </button>
          )}
          <button type="button" className="btn-ghost btn-sm" onClick={onCancel}>
            <X size={13} /><span>Cancel</span>
          </button>
        </div>
      </div>

      {mode === 'create' && view === 'form' && (
        <div className="template-bar">
          <span className="template-bar-label">
            <Sparkles size={13} /> Quick start template:
          </span>
          <button type="button" className="chip" onClick={() => applyTemplate('rest')}>REST API example</button>
          <button type="button" className="chip" onClick={() => applyTemplate('db')}>Postgres DB example</button>
          <button type="button" className="chip" onClick={() => applyTemplate('csv')}>CSV file example</button>
        </div>
      )}

      {error && (
        <div className="banner error" role="alert">
          <AlertCircle size={15} />
          <div className="banner-body">{error}</div>
          <button type="button" className="btn-ghost btn-icon btn-sm" aria-label="Dismiss" onClick={() => setError(null)}>
            <X size={13} />
          </button>
        </div>
      )}

      {view === 'json' ? (
        <>
          <div className="code-panel">
            <div className="code-panel-header">
              <span>definition (JSON / YAML)</span>
              <span>Server validates strictly on save</span>
            </div>
            <textarea
              className="definition-edit"
              aria-label="Definition JSON or YAML"
              spellCheck={false}
              value={jsonText}
              onChange={(e) => setJsonText(e.target.value)}
            />
          </div>
          <div className="wz-actions">
            <button type="button" className="secondary" onClick={onCancel}>Cancel</button>
            <button type="button" className="primary" disabled={busy || !jsonText.trim()} onClick={save}>
              {busy ? <Loader2 size={14} className="spin" /> : <Save size={14} />}
              <span>{busy ? 'Saving…' : mode === 'create' ? 'Create pipe' : 'Save changes'}</span>
            </button>
          </div>
        </>
      ) : (
        <>
          <nav className="wz-stepper" aria-label="Definition sections">
            {STEPS.map((s, i) => {
              const stepHasIssues = i < 4 && (issuesByStep[i]?.length ?? 0) > 0
              const isDone = i < 4 && !stepHasIssues && (i < step || mode === 'edit')
              return (
                <button
                  key={s.label}
                  type="button"
                  className={i === step ? 'active' : isDone ? 'done' : ''}
                  onClick={() => { setError(null); setStep(i) }}
                >
                  <span className="wz-step-num">
                    {isDone ? <Check size={11} strokeWidth={2.5} /> : i + 1}
                  </span>
                  <span>{s.label}</span>
                  {i === 2 && m.stages.length > 0 ? (
                    <span className="wz-opt-tag">{m.stages.length}</span>
                  ) : s.optional ? (
                    <span className="wz-opt-tag">Optional</span>
                  ) : null}
                  {stepHasIssues && i !== step && (mode === 'edit' || i < step) && (
                    <span className="wz-warn-dot" title={`${issuesByStep[i].length} item(s) need attention`} />
                  )}
                </button>
              )
            })}
          </nav>

          {m.multiStream && (
            <div className="stream-bar">
              <span className="stream-bar-label">Editing source</span>
              <div className="stream-tabs">
                {m.streams.map((stream, i) => (
                  <div key={i} className={`stream-tab ${i === m.activeStream ? 'active' : ''}`}>
                    <button type="button" onClick={() => selectStream(i)}>
                      <span className="truncate">{stream.streamName || `Source ${i + 1}`}</span>
                      <span className="muted mono">{stream.targetTable || '—'}</span>
                    </button>
                    <button
                      type="button"
                      className="btn-ghost btn-icon btn-sm"
                      title="Remove source"
                      onClick={() => removeStream(i)}
                    >
                      <Trash2 size={12} />
                    </button>
                  </div>
                ))}
              </div>
            </div>
          )}

          <div className="wz-body">
            {/* ==================== STEP 0: SOURCE & CONNECTION ==================== */}
            {step === 0 && (
              <>
                <div className="wz-section">
                  <div className="wz-section-head">
                    <h3>1. Pipeline identity</h3>
                    <span className="muted" style={{ fontSize: '12px' }}>Required</span>
                  </div>
                  <div className="wz-grid">
                    <Field
                      label="Pipe name"
                      value={m.name}
                      onChange={(v) => set({ name: v })}
                      placeholder="customer-master"
                      help="Unique identifier used in API routes and audit logs."
                    />
                    <Field
                      label="Description (optional)"
                      value={m.description}
                      onChange={(v) => set({ description: v })}
                      placeholder="Syncs customer directory from CRM API"
                    />
                  </div>
                </div>

                <div className="wz-section">
                  <div className="wz-section-head">
                    <h3>Sources</h3>
                    <button type="button" className="secondary btn-sm" onClick={addStream}>
                      <Plus size={13} /><span>Add source</span>
                    </button>
                  </div>
                  <p className="wz-step-desc">
                    Add a source for each endpoint, table, or CSV file. The source bar above the
                    steps selects which source every remaining step edits.
                  </p>
                  {m.multiStream ? (
                    <div className="wz-grid">
                      <Field
                        label="Source name"
                        value={m.streamName}
                        onChange={(v) => set({ streamName: v })}
                        placeholder="profile"
                      />
                      <Field
                        label="Landing table"
                        value={m.targetTable}
                        onChange={(v) => set({ targetTable: v })}
                        placeholder="stg_profile"
                      />
                      <Select
                        label="Orphans"
                        value={m.orphans || 'tolerate'}
                        onChange={(v) => set({ orphans: v })}
                        options={['tolerate', 'flag', 'cascade']}
                        help="What happens to child rows when a parent row is filtered out."
                      />
                    </div>
                  ) : (
                    <p className="muted" style={{ fontSize: '12.5px' }}>
                      Single source — add a source to configure several in one pipe.
                    </p>
                  )}
                </div>

                <div className="wz-section">
                  <div className="wz-section-head">
                    <h3>Pseudonym domains</h3>
                    <button type="button" className="secondary btn-sm" onClick={addPseudonym}>
                      <Plus size={13} /><span>Add domain</span>
                    </button>
                  </div>
                  <p className="wz-step-desc">
                    Fields in one domain share a key, so the same value anonymizes identically
                    across tables and joins keep working.
                  </p>
                  {m.pseudonym.length === 0 ? (
                    <p className="muted" style={{ fontSize: '12.5px' }}>No pseudonym domains configured.</p>
                  ) : (
                    <div className="stream-list">
                      {m.pseudonym.map((d, i) => (
                        <div className="wz-subcard stream-card" key={i}>
                          <div className="wz-grid">
                            <Field
                              label="Domain name"
                              value={d.name || ''}
                              onChange={(v) => set({ pseudonym: m.pseudonym.map((p, j) => (j === i ? { ...p, name: v } : p)) })}
                              placeholder="profile_id"
                            />
                            <Field
                              label="Key secret ref"
                              value={d.keyRef || ''}
                              onChange={(v) => set({ pseudonym: m.pseudonym.map((p, j) => (j === i ? { ...p, keyRef: v } : p)) })}
                              placeholder="secret:ANON_KEY"
                            />
                            <Field
                              label="Fields (stream.field, …)"
                              value={(d.fields || []).join(', ')}
                              onChange={(v) => set({
                                pseudonym: m.pseudonym.map((p, j) => (j === i ? { ...p, fields: splitList(v) } : p)),
                              })}
                              placeholder="profile.id, order.profile_id"
                            />
                          </div>
                          <button
                            type="button"
                            className="btn-ghost btn-sm"
                            onClick={() => set({ pseudonym: m.pseudonym.filter((_, j) => j !== i) })}
                          >
                            <Trash2 size={13} /><span>Remove domain</span>
                          </button>
                        </div>
                      ))}
                    </div>
                  )}
                </div>

                <div className="wz-section">
                  <div className="wz-section-head">
                    <h3>2. Source type</h3>
                  </div>
                  <div className="source-cards" role="radiogroup" aria-label="Source type">
                    {[
                      { id: 'rest', title: 'REST API', desc: 'Pull JSON records from an HTTP endpoint', icon: Globe },
                      { id: 'db', title: 'SQL Database', desc: 'Read from Postgres, SQLite, or MySQL', icon: Database },
                      { id: 'csv', title: 'CSV File', desc: 'Ingest CSV from object storage or disk', icon: FileSpreadsheet },
                    ].map((opt) => {
                      const Icon = opt.icon
                      const active = m.sourceType === opt.id
                      return (
                        <button
                          key={opt.id}
                          type="button"
                          role="radio"
                          aria-checked={active}
                          className={`source-card ${active ? 'active' : ''}`}
                          onClick={() => set({ sourceType: opt.id })}
                        >
                          <span className="source-card-icon"><Icon size={18} /></span>
                          <span className="source-card-text">
                            <strong>{opt.title}</strong>
                            <small>{opt.desc}</small>
                          </span>
                        </button>
                      )
                    })}
                  </div>
                </div>

                <div className="wz-section">
                  <div className="wz-section-head">
                    <h3>3. Connection &amp; authentication</h3>
                  </div>

                  {m.sourceType === 'rest' && (
                    <>
                      <div className="wz-grid">
                        <Field
                          label="Base URL"
                          value={m.baseUrl}
                          onChange={(v) => set({ baseUrl: v })}
                          placeholder="https://api.example.com"
                        />
                        <Field
                          label="Resource path"
                          value={m.resource}
                          onChange={(v) => set({ resource: v })}
                          placeholder="/v1/customers"
                        />
                      </div>

                      <div className="wz-grid">
                        <Select
                          label="Authentication"
                          value={m.authType}
                          onChange={(v) => set({ authType: v })}
                          options={['apikey', 'bearer', 'basic', 'oauth2-client-credentials', 'hmac', 'mtls']}
                        />
                        {['apikey', 'bearer', 'basic', 'hmac'].includes(m.authType) && (
                          <Field
                            label="Credential ref"
                            value={m.authRef}
                            onChange={(v) => set({ authRef: v })}
                            placeholder="secret:API_KEY"
                            secretHint
                          />
                        )}
                        {m.authType === 'apikey' && (
                          <Field label="API key header" value={m.header} onChange={(v) => set({ header: v })} placeholder="X-API-Key" />
                        )}
                        {m.authType === 'basic' && (
                          <Field label="Username" value={m.username} onChange={(v) => set({ username: v })} placeholder="demo-user or secret:USER" />
                        )}
                      </div>

                      {m.authType === 'oauth2-client-credentials' && (
                        <div className="wz-grid">
                          <Field label="Client ID" value={m.clientId} onChange={(v) => set({ clientId: v })} />
                          <Field label="Client secret ref" value={m.clientSecretRef} onChange={(v) => set({ clientSecretRef: v })} placeholder="secret:CLIENT_SECRET" secretHint />
                          <Field label="Token URL" value={m.tokenUrl} onChange={(v) => set({ tokenUrl: v })} placeholder="https://auth.example.com/oauth/token" />
                          <Field label="Scope (optional)" value={m.scope} onChange={(v) => set({ scope: v })} />
                        </div>
                      )}

                      {m.authType === 'hmac' && (
                        <div className="wz-grid">
                          <Field label="Algorithm" value={m.algorithm} onChange={(v) => set({ algorithm: v })} placeholder="SHA256" />
                          <Field label="Signature header" value={m.signHeader} onChange={(v) => set({ signHeader: v })} placeholder="X-Signature" />
                        </div>
                      )}

                      {m.authType === 'mtls' && (
                        <div className="wz-grid">
                          <Field label="Cert ref" value={m.certRef} onChange={(v) => set({ certRef: v })} placeholder="secret:CERT" secretHint />
                          <Field label="Key ref" value={m.keyRef} onChange={(v) => set({ keyRef: v })} placeholder="secret:KEY" secretHint />
                          <Field label="CA ref (optional)" value={m.caRef} onChange={(v) => set({ caRef: v })} placeholder="secret:CA" secretHint />
                        </div>
                      )}
                    </>
                  )}

                  {m.sourceType === 'db' && (
                    <>
                      <div className="wz-grid">
                        <Field
                          label="Driver"
                          value={m.driver}
                          onChange={(v) => set({ driver: v })}
                          placeholder="postgres"
                          help="Registered SQL driver (e.g. postgres, sqlite3)."
                        />
                        <div className="field">
                          <span className="field-label">Connection method</span>
                          <div className="segmented" style={{ alignSelf: 'flex-start' }}>
                            <button type="button" className={dbConnMode === 'dsn' ? 'active' : ''} onClick={() => setDbConnMode('dsn')}>
                              DSN secret ref
                            </button>
                            <button type="button" className={dbConnMode === 'params' ? 'active' : ''} onClick={() => setDbConnMode('params')}>
                              Host parameters
                            </button>
                          </div>
                        </div>
                      </div>

                      {dbConnMode === 'dsn' ? (
                        <Field
                          label="DSN secret ref"
                          value={m.dsnRef}
                          onChange={(v) => set({ dsnRef: v })}
                          placeholder="secret:DB_DSN"
                          secretHint
                        />
                      ) : (
                        <>
                          <div className="wz-grid">
                            <Field label="Host" value={m.host} onChange={(v) => set({ host: v })} placeholder="db.example.com" />
                            <Field label="Port" value={m.port} onChange={(v) => set({ port: v })} placeholder="5432" />
                            <Field label="Database" value={m.dbname} onChange={(v) => set({ dbname: v })} />
                            <Field label="User" value={m.user} onChange={(v) => set({ user: v })} />
                          </div>
                          <div className="wz-grid">
                            <Field label="Password ref" value={m.passRef} onChange={(v) => set({ passRef: v })} placeholder="secret:DB_PASS" secretHint />
                            <Field label="SSL mode" value={m.sslMode} onChange={(v) => set({ sslMode: v })} placeholder="require" />
                          </div>
                        </>
                      )}

                      <div className="field">
                        <span className="field-label">What to read</span>
                        <div className="segmented" style={{ alignSelf: 'flex-start', marginBottom: '4px' }}>
                          <button type="button" className={dbPullMode === 'table' ? 'active' : ''} onClick={() => setDbPullMode('table')}>
                            Table name
                          </button>
                          <button type="button" className={dbPullMode === 'query' ? 'active' : ''} onClick={() => setDbPullMode('query')}>
                            Custom SQL query
                          </button>
                        </div>
                        {dbPullMode === 'table' ? (
                          <Field label="Table" value={m.table} onChange={(v) => set({ table: v, query: '' })} placeholder="customers" />
                        ) : (
                          <Field label="SQL query" value={m.query} onChange={(v) => set({ query: v, table: '' })} placeholder="SELECT id, name FROM customers WHERE active = true" />
                        )}
                      </div>
                    </>
                  )}

                  {m.sourceType === 'csv' && (
                    <>
                      <div className="segmented" style={{ alignSelf: 'flex-start' }}>
                        <button type="button" className={csvMode === 's3' ? 'active' : ''} onClick={() => setCsvMode('s3')}>
                          Object storage (S3)
                        </button>
                        <button type="button" className={csvMode === 'local' ? 'active' : ''} onClick={() => setCsvMode('local')}>
                          Local file path (dev)
                        </button>
                      </div>

                      {csvMode === 's3' ? (
                        <div className="wz-grid">
                          <Field label="Bucket" value={m.bucket} onChange={(v) => set({ bucket: v })} placeholder="uploads" />
                          <Field label="Object key" value={m.objectKey} onChange={(v) => set({ objectKey: v })} placeholder="customers.csv" />
                        </div>
                      ) : (
                        <Field label="Local path" value={m.path} onChange={(v) => set({ path: v })} placeholder="/tmp/customers.csv" />
                      )}

                      <div className="wz-grid" style={{ alignItems: 'center' }}>
                        <Field label="Delimiter" value={m.delimiter} onChange={(v) => set({ delimiter: v })} placeholder="," />
                        <div style={{ paddingTop: '18px' }}>
                          <CheckBox label="First row contains column headers" checked={m.hasHeader} onChange={(v) => set({ hasHeader: v })} />
                        </div>
                      </div>
                    </>
                  )}

                  <div className="wz-disclosure">
                    <button
                      type="button"
                      className="btn-ghost btn-sm"
                      onClick={() => setShowAdvanced((s) => !s)}
                    >
                      <SlidersHorizontal size={13} />
                      <span>Advanced {m.sourceType === 'csv' ? 'encoding' : 'pagination & egress'}</span>
                      {showAdvanced ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
                    </button>

                    {showAdvanced && (
                      <div className="wz-disclosure-body">
                        {m.sourceType === 'rest' && (
                          <Field
                            label="Allowed egress hosts (comma separated, optional)"
                            value={m.allowedHosts}
                            onChange={(v) => set({ allowedHosts: v })}
                            placeholder="api.example.com"
                            help="Fail-closed SSRF allowlist for outbound HTTP requests."
                          />
                        )}
                        {(m.sourceType === 'rest' || m.sourceType === 'db') && (
                          <>
                            <div className="wz-grid">
                              <Select label="Pagination" value={m.pagination} onChange={(v) => set({ pagination: v })} options={['none', 'offset', 'page', 'cursor']} />
                              <Field label="Page size" value={m.pageSize} onChange={(v) => set({ pageSize: v })} placeholder="500" />
                            </div>
                            {m.pagination === 'cursor' && (
                              <div className="wz-grid">
                                <Field label="Cursor header" value={m.cursorHeader} onChange={(v) => set({ cursorHeader: v })} placeholder="X-Next-Cursor" />
                                <Field label="Cursor JSON field" value={m.cursorField} onChange={(v) => set({ cursorField: v })} placeholder="next_cursor" />
                              </div>
                            )}
                            <div className="wz-grid">
                              <Field label="Records path (envelope)" value={m.recordsPath} onChange={(v) => set({ recordsPath: v })} placeholder="data.items" />
                              <Field label="Total field (envelope)" value={m.totalField} onChange={(v) => set({ totalField: v })} placeholder="data.total" />
                            </div>
                          </>
                        )}
                        {m.sourceType === 'csv' && (
                          <>
                            <Field
                              label="Additional files (comma separated)"
                              value={m.csvFiles}
                              onChange={(v) => set({ csvFiles: v })}
                              placeholder="/tmp/orders.csv, /tmp/invoices.csv"
                              help="Leave empty to use the single path or object key above."
                            />
                            <Select
                              label="File mode"
                              value={m.csvMode || 'union'}
                              onChange={(v) => set({ csvMode: v })}
                              options={['union', 'split']}
                              help="Union appends every file into one table; split creates one table per file."
                            />
                            <Field label="Character encoding" value={m.encoding} onChange={(v) => set({ encoding: v })} placeholder="utf-8" />
                          </>
                        )}
                      </div>
                    )}
                  </div>
                </div>
              </>
            )}

            {/* ==================== STEP 1: FIELDS & MAPPING ==================== */}
            {step === 1 && (
              <>
                <div className="wz-section">
                  <div className="wz-section-head">
                    <h3>Target landing table</h3>
                    {naturalField?.name ? (
                      <span className="badge orange">
                        <Key size={11} /> Key: {naturalField.name} → {m.identityLocal || naturalField.name}
                      </span>
                    ) : (
                      <span className="badge partial">Select 1 natural key below</span>
                    )}
                  </div>
                  <div className="wz-grid" style={{ alignItems: 'end' }}>
                    <Field
                      label="Landing table name"
                      value={m.targetTable}
                      onChange={(v) => set({ targetTable: v })}
                      placeholder="stg_customers"
                      help="Table created in the disposable landing database."
                    />
                    <div style={{ paddingBottom: '8px' }}>
                      <CheckBox
                        label="Reject unmapped remote fields (strict mode)"
                        checked={m.strictUnknownFields}
                        onChange={(v) => set({ strictUnknownFields: v })}
                      />
                    </div>
                    <Field
                      label="References (table:key:parentKey, …)"
                      value={m.references}
                      onChange={(v) => set({ references: v })}
                      placeholder="profile:profile_id:external_id"
                      help="Foreign keys to other sources in this pipe; used for joins and orphan handling."
                    />
                  </div>
                </div>

                <div className="wz-section">
                  <div className="wz-section-head">
                    <div>
                      <h3>Fields &amp; column mapping</h3>
                      <p className="wz-step-desc">
                        Define each incoming field and how it lands locally. Click the <Key size={12} style={{ verticalAlign: '-1px' }} /> button to mark the unique natural key.
                      </p>
                    </div>
                    <button type="button" className="secondary btn-sm" onClick={addFieldRow}>
                      <Plus size={13} /><span>Add field</span>
                    </button>
                  </div>

                  <datalist id={transformListId}>
                    {TRANSFORM_SUGGESTIONS.map((t) => <option key={t} value={t} />)}
                  </datalist>

                  {m.schema.length === 0 ? (
                    <div className="empty-state" style={{ padding: '28px 20px' }}>
                      <h3>No fields configured yet</h3>
                      <p>Add your first field to define both the remote schema and the local landing column in one place.</p>
                      <button type="button" className="primary btn-sm" onClick={addFieldRow}>
                        <Plus size={13} /><span>Add first field</span>
                      </button>
                    </div>
                  ) : (
                    <div className="field-mapper">
                      <div className="fm-head">
                        <span>Key</span>
                        <span>Remote field</span>
                        <span>Remote type</span>
                        <span aria-hidden="true" />
                        <span>Local column</span>
                        <span>Local type</span>
                        <span>Transform</span>
                        <span style={{ textAlign: 'right' }}>Options</span>
                      </div>

                      {m.schema.map((sc, idx) => {
                        const mapIdx = findMappingIndex(sc.name)
                        const mp = mapIdx >= 0 ? m.mapping[mapIdx] : null
                        const isKey = sc.key === 'natural'
                        const isOpen = expandedRow === idx
                        const hasConstraint =
                          sc.type === 'decimal' || sc.type === 'enum' || ['date', 'datetime', 'time'].includes(sc.type)
                        return (
                          <div key={idx} className={`fm-row-wrap ${isKey ? 'is-key' : ''}`}>
                            <div className="fm-row">
                              <button
                                type="button"
                                className={`fm-key-btn ${isKey ? 'active' : ''}`}
                                title={isKey ? 'Natural key (unique identifier)' : 'Set as natural key'}
                                aria-label={`Set ${sc.name || `field ${idx + 1}`} as natural key`}
                                onClick={() => setNaturalKey(idx)}
                              >
                                <Key size={13} />
                              </button>

                              <input
                                aria-label="Remote field name"
                                placeholder="account_id"
                                value={sc.name}
                                onChange={(e) => updateRemoteName(idx, e.target.value)}
                              />

                              <Select
                                ariaLabel="Remote field type"
                                value={sc.type}
                                onChange={(v) => updateRemoteType(idx, v)}
                                options={FIELD_TYPES}
                              />

                              <span className="fm-arrow" aria-hidden="true">
                                <ArrowRight size={14} />
                              </span>

                              <input
                                aria-label="Local column name"
                                placeholder={mp ? 'local_col' : '(unmapped)'}
                                disabled={!mp}
                                value={mp ? mp.local : ''}
                                onChange={(e) => updateMappedField(idx, { local: e.target.value })}
                              />

                              {mp ? (
                                <Select
                                  ariaLabel="Local column type"
                                  value={mp.type}
                                  onChange={(v) => updateMappedField(idx, { type: v })}
                                  options={FIELD_TYPES}
                                />
                              ) : (
                                <span className="muted" style={{ fontSize: '12px', padding: '0 8px' }}>—</span>
                              )}

                              <input
                                aria-label="Transform"
                                list={transformListId}
                                placeholder="e.g. trim"
                                disabled={!mp}
                                value={mp ? mp.transform : ''}
                                onChange={(e) => updateMappedField(idx, { transform: e.target.value })}
                              />

                              <div className="fm-actions">
                                <button
                                  type="button"
                                  className={`btn-ghost btn-icon btn-sm ${isOpen || hasConstraint ? 'has-opts' : ''}`}
                                  title="Field constraints & options"
                                  aria-label="Toggle field constraints"
                                  onClick={() => setExpandedRow(isOpen ? null : idx)}
                                >
                                  <SlidersHorizontal size={13} />
                                </button>
                                <button
                                  type="button"
                                  className="btn-ghost btn-icon btn-sm"
                                  title="Remove field"
                                  aria-label={`Remove field ${sc.name || idx + 1}`}
                                  onClick={() => removeFieldRow(idx)}
                                >
                                  <Trash2 size={13} />
                                </button>
                              </div>
                            </div>

                            {isOpen && (
                              <div className="fm-drawer">
                                <div className="row" style={{ gap: '18px' }}>
                                  <CheckBox
                                    label="Required (reject null/missing)"
                                    checked={sc.required}
                                    onChange={(v) => updateSchemaField(idx, { required: v })}
                                  />
                                  <CheckBox
                                    label="Map to landing table"
                                    checked={Boolean(mp)}
                                    onChange={(v) => toggleMapped(idx, v)}
                                  />
                                </div>

                                <div className="wz-grid" style={{ marginTop: '10px' }}>
                                  {sc.type === 'decimal' && (
                                    <>
                                      <Field label="Precision" value={sc.precision} onChange={(v) => updateSchemaField(idx, { precision: v })} placeholder="18" />
                                      <Field label="Scale" value={sc.scale} onChange={(v) => updateSchemaField(idx, { scale: v })} placeholder="2" />
                                    </>
                                  )}
                                  {sc.type === 'enum' && (
                                    <Field
                                      label="Allowed enum values (comma separated)"
                                      value={sc.values}
                                      onChange={(v) => updateSchemaField(idx, { values: v })}
                                      placeholder="active, frozen, closed"
                                    />
                                  )}
                                  {['date', 'datetime', 'time'].includes(sc.type) && (
                                    <Field
                                      label="Timestamp / date format"
                                      value={sc.format}
                                      onChange={(v) => updateSchemaField(idx, { format: v })}
                                      placeholder="RFC3339"
                                    />
                                  )}
                                </div>
                              </div>
                            )}
                          </div>
                        )
                      })}

                      <div className="fm-footer">
                        <button type="button" className="secondary btn-sm" onClick={addFieldRow}>
                          <Plus size={13} /><span>Add field</span>
                        </button>
                        <span className="muted" style={{ fontSize: '12px' }}>
                          {m.schema.length} schema field{m.schema.length === 1 ? '' : 's'} · {m.mapping.length} mapped
                        </span>
                      </div>
                    </div>
                  )}

                  <div className="wz-subcard" style={{ marginTop: '12px' }}>
                    <div className="wz-subcard-head">
                      <span className="wz-subcard-title">Additional custom mappings ({extraMappings.length})</span>
                      <button type="button" className="btn-ghost btn-sm" onClick={addCustomMapping}>
                        <Plus size={13} /><span>Add custom mapping</span>
                      </button>
                    </div>
                    {extraMappings.length === 0 ? (
                      <p className="wz-step-desc">
                        No custom mappings. Add one to combine several remote fields into a single local column
                        (for example <code>first_name, last_name</code> with <code>concat(" ")</code>).
                      </p>
                    ) : (
                      extraMappings.map(({ row, idx }) => (
                        <div className="wz-grid" key={idx}>
                          <Field
                            label="Remote (comma-separated for N:1)"
                            value={row.remote}
                            onChange={(v) => setM((p) => ({ ...p, mapping: p.mapping.map((r, i) => (i === idx ? { ...r, remote: v } : r)) }))}
                          />
                          <Field
                            label="Local"
                            value={row.local}
                            onChange={(v) => setM((p) => ({ ...p, mapping: p.mapping.map((r, i) => (i === idx ? { ...r, local: v } : r)) }))}
                          />
                          <Select
                            label="Type"
                            value={row.type}
                            onChange={(v) => setM((p) => ({ ...p, mapping: p.mapping.map((r, i) => (i === idx ? { ...r, type: v } : r)) }))}
                            options={FIELD_TYPES}
                          />
                          <Field
                            label="Transform"
                            value={row.transform}
                            onChange={(v) => setM((p) => ({ ...p, mapping: p.mapping.map((r, i) => (i === idx ? { ...r, transform: v } : r)) }))}
                          />
                          <button type="button" className="btn-ghost btn-icon btn-sm" title="Remove mapping" onClick={() => removeMapping(idx)}>
                            <Trash2 size={13} />
                          </button>
                        </div>
                      ))
                    )}
                  </div>
                </div>
              </>
            )}

            {/* ==================== STEP 2: PREPROCESSING STAGES ==================== */}
            {step === 2 && (
              <>
                <div className="wz-section-head">
                  <div>
                    <h3>Preprocessing pipeline stages</h3>
                    <p className="wz-step-desc">
                      Optional ordered stages applied after pulling records and before mapping to the landing table.
                    </p>
                  </div>
                  <div className="row">
                    {STAGE_TYPES.map((t) => (
                      <button key={t} type="button" className="chip" onClick={() => addStage(t)}>
                        + {t}
                      </button>
                    ))}
                  </div>
                </div>

                {m.stages.length === 0 ? (
                  <div className="empty-state" style={{ padding: '28px 20px' }}>
                    <div className="empty-icon"><Filter size={18} /></div>
                    <h3>No preprocessing stages</h3>
                    <p>Records will flow directly from the source schema into your landing table mapping. Add a stage to filter, anonymize, dedupe, derive, or group data.</p>
                    <button type="button" className="secondary btn-sm" onClick={() => addStage('filter')}>
                      <Plus size={13} /><span>Add first stage</span>
                    </button>
                  </div>
                ) : (
                  <div>
                    {m.stages.map((st, idx) => (
                      <div className="stage-card" key={idx}>
                        <div className="stage-head">
                          <span className="stage-num">{idx + 1}</span>
                          <Select
                            ariaLabel={`Stage ${idx + 1} type`}
                            value={st.type}
                            onChange={(v) => changeStageType(idx, v)}
                            options={STAGE_TYPES}
                          />
                          <span className="muted" style={{ fontSize: '12px', flex: 1, minWidth: '160px' }}>
                            {STAGE_DESCRIPTIONS[st.type]}
                          </span>
                          <div className="row">
                            <button
                              type="button"
                              className="btn-ghost btn-icon btn-sm"
                              title="Move up"
                              aria-label="Move stage up"
                              disabled={idx === 0}
                              onClick={() => moveStage(idx, -1)}
                            >
                              <ArrowUp size={13} />
                            </button>
                            <button
                              type="button"
                              className="btn-ghost btn-icon btn-sm"
                              title="Move down"
                              aria-label="Move stage down"
                              disabled={idx === m.stages.length - 1}
                              onClick={() => moveStage(idx, 1)}
                            >
                              <ArrowDown size={13} />
                            </button>
                            <button
                              type="button"
                              className="btn-danger btn-icon btn-sm"
                              title="Remove stage"
                              aria-label={`Remove stage ${idx + 1}`}
                              onClick={() => removeStage(idx)}
                            >
                              <Trash2 size={13} />
                            </button>
                          </div>
                        </div>

                        {st.type === 'filter' && (
                          <Field
                            label="Filter expression (where)"
                            value={st.where}
                            onChange={(v) => updateStage(idx, { where: v })}
                            placeholder='status == "active" && balance > 0'
                          />
                        )}

                        {st.type === 'dedupe' && (
                          <div className="wz-grid">
                            <Field
                              label="Key fields (comma separated)"
                              value={st.key}
                              onChange={(v) => updateStage(idx, { key: v })}
                              placeholder="account_id"
                            />
                            <Select
                              label="Keep"
                              value={st.keep}
                              onChange={(v) => updateStage(idx, { keep: v })}
                              options={['first', 'last']}
                            />
                          </div>
                        )}

                        {st.type === 'sort' && (
                          <div className="wz-grid">
                            <Field
                              label="Sort by fields (comma separated)"
                              value={st.by}
                              onChange={(v) => updateStage(idx, { by: v })}
                              placeholder="created_at, account_id"
                            />
                            <Select
                              label="Order"
                              value={st.order}
                              onChange={(v) => updateStage(idx, { order: v })}
                              options={['asc', 'desc']}
                            />
                          </div>
                        )}

                        {st.type === 'derive' && (
                          <div className="wz-grid">
                            <Field
                              label="New field name"
                              value={st.name}
                              onChange={(v) => updateStage(idx, { name: v })}
                              placeholder="full_name"
                            />
                            <Field
                              label="Expression"
                              value={st.expression}
                              onChange={(v) => updateStage(idx, { expression: v })}
                              placeholder='first_name + " " + last_name'
                            />
                          </div>
                        )}

                        {st.type === 'select' && (
                          <Field
                            label="Fields to keep (comma separated)"
                            value={st.select}
                            onChange={(v) => updateStage(idx, { select: v })}
                            placeholder="account_id, holder_name, status"
                          />
                        )}

                        {st.type === 'anonymize' && (
                          <>
                            {st.fields.map((af, fi) => (
                              <div className="wz-subcard" key={fi}>
                                <div className="wz-subcard-head">
                                  <span className="wz-subcard-title">Anonymize field #{fi + 1}</span>
                                  <button
                                    type="button"
                                    className="btn-ghost btn-icon btn-sm"
                                    title="Remove field"
                                    onClick={() => updateStage(idx, { fields: st.fields.filter((_, j) => j !== fi) })}
                                  >
                                    <Trash2 size={13} />
                                  </button>
                                </div>
                                <div className="wz-grid">
                                  <Field label="Field name" value={af.name} onChange={(v) => updateAnonField(idx, fi, { name: v })} placeholder="email" />
                                  <Select label="Strategy" value={af.strategy} onChange={(v) => updateAnonField(idx, fi, { strategy: v })} options={ANONYMIZE_STRATEGIES} />
                                  {af.strategy === 'hash' && (
                                    <Field label="Salt key ref (optional)" value={af.keyRef} onChange={(v) => updateAnonField(idx, fi, { keyRef: v })} placeholder="secret:ANON_SALT" secretHint />
                                  )}
                                  {af.strategy === 'mask' && (
                                    <>
                                      <Field label="Visible chars" value={af.maskChars} onChange={(v) => updateAnonField(idx, fi, { maskChars: v })} placeholder="2" />
                                      <Select label="Preserve" value={af.preserve} onChange={(v) => updateAnonField(idx, fi, { preserve: v })} options={['', 'domain']} />
                                    </>
                                  )}
                                  {af.strategy === 'generalize' && (
                                    <Select label="Bucket" value={af.bucket} onChange={(v) => updateAnonField(idx, fi, { bucket: v })} options={GENERALIZE_BUCKETS} />
                                  )}
                                  {af.strategy === 'suppress' && (
                                    <div style={{ paddingTop: '22px' }}>
                                      <CheckBox label="Drop column completely" checked={af.drop} onChange={(v) => updateAnonField(idx, fi, { drop: v })} />
                                    </div>
                                  )}
                                </div>
                              </div>
                            ))}
                            <button
                              type="button"
                              className="secondary btn-sm"
                              onClick={() => updateStage(idx, {
                                fields: [...st.fields, { name: '', strategy: 'mask', keyRef: '', maskChars: '2', preserve: '', bucket: 'year', drop: false }],
                              })}
                            >
                              <Plus size={13} /><span>Add anonymize field</span>
                            </button>
                          </>
                        )}

                        {st.type === 'group' && (
                          <>
                            <Field
                              label="Group by fields (comma separated)"
                              value={st.by}
                              onChange={(v) => updateStage(idx, { by: v })}
                              placeholder="status"
                            />
                            {st.aggregates.map((ag, ai) => (
                              <div className="wz-subcard" key={ai}>
                                <div className="wz-subcard-head">
                                  <span className="wz-subcard-title">Aggregate #{ai + 1}</span>
                                  <button
                                    type="button"
                                    className="btn-ghost btn-icon btn-sm"
                                    title="Remove aggregate"
                                    onClick={() => updateStage(idx, { aggregates: st.aggregates.filter((_, j) => j !== ai) })}
                                  >
                                    <Trash2 size={13} />
                                  </button>
                                </div>
                                <div className="wz-grid">
                                  <Field label="Output column" value={ag.name} onChange={(v) => updateAggregate(idx, ai, { name: v })} placeholder="total_balance" />
                                  <Select label="Operation" value={ag.op} onChange={(v) => updateAggregate(idx, ai, { op: v })} options={AGGREGATE_OPS} />
                                  {ag.op !== 'count' && (
                                    <Field label="Source field" value={ag.field} onChange={(v) => updateAggregate(idx, ai, { field: v })} placeholder="balance" />
                                  )}
                                </div>
                              </div>
                            ))}
                            <button
                              type="button"
                              className="secondary btn-sm"
                              onClick={() => updateStage(idx, {
                                aggregates: [...st.aggregates, { name: '', op: 'sum', field: '' }],
                              })}
                            >
                              <Plus size={13} /><span>Add aggregate</span>
                            </button>
                          </>
                        )}
                      </div>
                    ))}
                  </div>
                )}
              </>
            )}

            {/* ==================== STEP 3: SECURITY & POLICIES ==================== */}
            {step === 3 && (
              <>
                <div className="banner info" style={{ marginBottom: 0 }}>
                  <Shield size={15} />
                  <div className="banner-body">
                    Safe production defaults are already applied (audit identifier hashing is ON, exponential retries enabled). Adjust only if needed.
                  </div>
                </div>

                <div className="policy-card">
                  <div className="policy-card-head">
                    <div className="row">
                      <Lock size={15} className="muted" />
                      <div>
                        <strong>Column encryption at rest (AES-GCM)</strong>
                        <p className="wz-step-desc">Encrypt sensitive landing columns before writing to the data plane.</p>
                      </div>
                    </div>
                    <CheckBox label="Enabled" checked={m.encryptionOn} onChange={(v) => set({ encryptionOn: v })} />
                  </div>
                  {m.encryptionOn && (
                    <div className="policy-card-body">
                      <Field
                        label="Encryption key ref"
                        value={m.encryptionKeyRef}
                        onChange={(v) => set({ encryptionKeyRef: v })}
                        placeholder="secret:PIPE_FIELD_KEY"
                        secretHint
                      />
                      {mappedColumns.length > 0 && (
                        <div className="field">
                          <span className="field-label">Select columns to encrypt</span>
                          <div className="col-chip-list">
                            {mappedColumns.map((col) => {
                              const active = encryptedSet.has(col)
                              return (
                                <button
                                  key={col}
                                  type="button"
                                  className={`col-chip ${active ? 'active' : ''}`}
                                  onClick={() => toggleEncryptedColumn(col)}
                                >
                                  {active && <Check size={12} />}
                                  <span>{col}</span>
                                </button>
                              )
                            })}
                          </div>
                        </div>
                      )}
                      <Field
                        label="Encrypted columns (comma separated)"
                        value={m.encryptionFields}
                        onChange={(v) => set({ encryptionFields: v })}
                        placeholder="holder_name, email"
                      />
                    </div>
                  )}
                </div>

                <div className="policy-card">
                  <div className="policy-card-head">
                    <div className="row">
                      <Shield size={15} className="muted" />
                      <div>
                        <strong>Audit &amp; identifier privacy</strong>
                        <p className="wz-step-desc">Control how entity identifiers and record outcomes are written to the audit ledger.</p>
                      </div>
                    </div>
                  </div>
                  <div className="policy-card-body">
                    <div className="wz-grid">
                      <Select
                        label="Hash identifiers in audit log"
                        value={m.hashIdentifiers}
                        onChange={(v) => set({ hashIdentifiers: v as FormModel['hashIdentifiers'] })}
                        options={['', 'true', 'false']}
                        help="Unset defaults to ON. Set false only if plaintext IDs are required."
                      />
                      {m.hashIdentifiers !== 'false' && (
                        <Field
                          label="Hash key ref (optional)"
                          value={m.hashKeyRef}
                          onChange={(v) => set({ hashKeyRef: v })}
                          placeholder="secret:PIPE_HASH_KEY"
                          secretHint
                        />
                      )}
                    </div>
                    <CheckBox
                      label="Log record-level successes (increases audit volume)"
                      checked={m.recordLevelSuccess}
                      onChange={(v) => set({ recordLevelSuccess: v })}
                    />
                  </div>
                </div>

                <div className="policy-card">
                  <div className="policy-card-head">
                    <div className="row">
                      <RefreshCw size={15} className="muted" />
                      <div>
                        <strong>Transient failure retries</strong>
                        <p className="wz-step-desc">Retry behavior when the upstream source returns temporary errors.</p>
                      </div>
                    </div>
                  </div>
                  <div className="policy-card-body">
                    <div className="wz-grid">
                      <Field label="Max attempts" value={m.retryMaxAttempts} onChange={(v) => set({ retryMaxAttempts: v })} placeholder="3" />
                      <Select label="Backoff strategy" value={m.retryBackoff} onChange={(v) => set({ retryBackoff: v })} options={['exponential', 'linear', 'fixed']} />
                    </div>
                  </div>
                </div>
              </>
            )}

            {/* ==================== STEP 4: REVIEW & SAVE ==================== */}
            {step === 4 && (
              <>
                <div className="wz-grid" style={{ marginBottom: '16px' }}>
                  <Dropdown
                    label="Project (optional)"
                    ariaLabel="Project"
                    value={projectId}
                    options={[
                      { value: '', label: 'Ungrouped' },
                      ...projects.map((project) => ({ value: project.ID, label: project.Name })),
                    ]}
                    onChange={setProjectId}
                    help="Group this pipe with others in a project."
                  />
                </div>
                {m.multiStream && (
                  <div className="review-sources">
                    <div className="wz-section-head">
                      <h3>Sources</h3>
                      <span className="badge blue">{m.streams.length}</span>
                    </div>
                    {m.streams.map((s, i) => (
                      <div className="review-source-row" key={i}>
                        <strong>{s.streamName || `Source ${i + 1}`}</strong>
                        <span className="badge orange">{s.sourceType}</span>
                        <code className="mono muted">{s.targetTable || '—'}</code>
                        <span className="muted">
                          {s.schema.length} field{s.schema.length === 1 ? '' : 's'} → {s.mapping.length} column{s.mapping.length === 1 ? '' : 's'}
                          {s.stages.length > 0 ? ` · ${s.stages.length} stage${s.stages.length === 1 ? '' : 's'}` : ''}
                        </span>
                      </div>
                    ))}
                  </div>
                )}
                <div className="review-flow">
                  <div className="review-node">
                    <span className="meta-label">Source</span>
                    <div className="row" style={{ marginTop: '4px' }}>
                      <span className="badge orange">{m.sourceType}</span>
                      {m.sourceType === 'rest' && <span className="badge blue">{m.authType || 'no auth'}</span>}
                    </div>
                    <strong className="mono truncate" title={sourceSummary} style={{ marginTop: '6px', display: 'block', fontSize: '12.5px' }}>
                      {sourceSummary}
                    </strong>
                  </div>

                  <span className="review-arrow" aria-hidden="true"><ArrowRight size={18} /></span>

                  <div className="review-node">
                    <span className="meta-label">Pipeline &amp; Mapping</span>
                    <strong style={{ marginTop: '6px', display: 'block' }}>
                      {m.schema.length} field{m.schema.length === 1 ? '' : 's'} → {m.mapping.length} column{m.mapping.length === 1 ? '' : 's'}
                    </strong>
                    <span className="muted" style={{ fontSize: '12px' }}>
                      {m.stages.length > 0 ? `${m.stages.length} stage${m.stages.length === 1 ? '' : 's'} · ` : ''}Key: <code>{reviewKey || '—'}</code>{!m.identityRemote.trim() && reviewKey ? ' (from group)' : ''}
                    </span>
                  </div>

                  <span className="review-arrow" aria-hidden="true"><ArrowRight size={18} /></span>

                  <div className="review-node">
                    <span className="meta-label">Landing Table</span>
                    <strong className="mono" style={{ marginTop: '6px', display: 'block' }}>
                      {m.targetTable || '—'}
                    </strong>
                    <span className="muted" style={{ fontSize: '12px' }}>
                      {m.encryptionOn ? `${splitList(m.encryptionFields).length} encrypted` : 'Standard storage'}
                    </span>
                  </div>
                </div>

                <div className="review-checklist">
                  <div className="wz-section-head">
                    <h3>Pre-flight validation</h3>
                    {issues.length === 0 ? (
                      <span className="badge enabled"><CheckCircle2 size={12} /> Ready to save</span>
                    ) : (
                      <span className="badge failed">{issues.length} issue{issues.length === 1 ? '' : 's'} to fix</span>
                    )}
                  </div>
                  {issues.length === 0 ? (
                    <p className="wz-step-desc">
                      All required fields are configured. The server will perform final strict validation on save.
                    </p>
                  ) : (
                    <ul className="checklist-items">
                      {issues.map((iss, i) => (
                        <li key={i}>
                          <AlertCircle size={14} />
                          <span>{iss.message}</span>
                          <button type="button" className="link" onClick={() => setStep(iss.step)}>
                            Fix in {STEPS[iss.step].short} →
                          </button>
                        </li>
                      ))}
                    </ul>
                  )}
                </div>

                <div>
                  <button
                    type="button"
                    className="btn-ghost btn-sm"
                    onClick={() => setShowReviewJson((s) => !s)}
                  >
                    <Code2 size={13} />
                    <span>{showReviewJson ? 'Hide generated JSON' : 'Inspect generated JSON'}</span>
                    {showReviewJson ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
                  </button>

                  {showReviewJson && (
                    <div className="code-panel" style={{ marginTop: '10px' }}>
                      <div className="code-panel-header">
                        <span>definition.json</span>
                        <button type="button" className="btn-sm" onClick={copyPreview}>
                          {copiedPreview ? <Check size={13} /> : <Copy size={13} />}
                          <span>{copiedPreview ? 'Copied' : 'Copy JSON'}</span>
                        </button>
                      </div>
                      <pre className="definition wz-preview">{preview}</pre>
                    </div>
                  )}
                </div>
              </>
            )}

            <div className="wz-actions">
              <button
                type="button"
                className="secondary"
                disabled={step === 0}
                onClick={() => { setError(null); setStep((s) => s - 1) }}
              >
                <ChevronLeft size={14} /><span>Back</span>
              </button>

              <span className="muted" style={{ fontSize: '12.5px' }}>
                Step {step + 1} of {STEPS.length}
              </span>

              <div className="row">
                {mode === 'edit' && step < STEPS.length - 1 && (
                  <button type="button" className="secondary" disabled={busy || issues.length > 0} onClick={save}>
                    {busy ? <Loader2 size={14} className="spin" /> : <Save size={14} />}
                    <span>Save changes</span>
                  </button>
                )}

                {step < STEPS.length - 1 ? (
                  <button type="button" className="primary" onClick={nextStep}>
                    <span>Next: {STEPS[step + 1].short}</span><ChevronRight size={14} />
                  </button>
                ) : (
                  <button type="button" className="primary" disabled={busy || issues.length > 0} onClick={save}>
                    {busy ? <Loader2 size={14} className="spin" /> : <Save size={14} />}
                    <span>{busy ? 'Saving…' : mode === 'create' ? 'Create pipe' : 'Save changes'}</span>
                  </button>
                )}
              </div>
            </div>
          </div>
        </>
      )}
    </section>
  )
}
