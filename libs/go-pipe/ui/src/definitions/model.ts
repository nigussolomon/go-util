// Form model for the pipe-definition wizard. It mirrors PipeDefinition but keeps
// every value as a string/boolean so controlled inputs are simple; conversion
// to/from the JSON shape happens at the edges.

type Obj = Record<string, any>

const obj = (v: any): Obj => (v && typeof v === 'object' && !Array.isArray(v) ? v : {})
const str = (v: any): string => (typeof v === 'string' ? v : v == null ? '' : String(v))
const bool = (v: any): boolean => v === true
const num = (v: any): number => (typeof v === 'number' && Number.isFinite(v) ? v : Number(v) || 0)
const arr = (v: any): any[] => (Array.isArray(v) ? v : [])
const intStr = (v: any): string => (v == null || v === 0 ? '' : String(v))
const refStr = (v: any): string => (Array.isArray(v) ? v.map(str).join(', ') : str(v))

export const splitList = (v: string): string[] =>
  v.split(',').map((s) => s.trim()).filter((s) => s.length > 0)

function toFieldRef(v: string): string | string[] {
  const parts = splitList(v)
  if (parts.length <= 1) return parts[0] ?? ''
  return parts
}

export interface SchemaRow {
  name: string
  type: string
  required: boolean
  key: string
  precision: string
  scale: string
  values: string
  format: string
}

export interface MapRow {
  remote: string
  local: string
  type: string
  transform: string
}

export interface AnonymizeFieldRow {
  name: string
  strategy: string
  keyRef: string
  maskChars: string
  preserve: string
  bucket: string
  drop: boolean
}

export interface AggregateRow {
  name: string
  op: string
  field: string
}

export interface StageRow {
  type: string
  fields: AnonymizeFieldRow[]
  where: string
  key: string
  keep: string
  by: string
  order: string
  aggregates: AggregateRow[]
  name: string
  expression: string
  select: string
}

// PerStreamFields is everything the wizard edits for one source. When a pipe has
// multiple streams, the guided form edits the active stream's snapshot and every
// step (source, fields, preprocessing, policy) switches with it.
export interface PerStreamFields {
  streamName: string
  sourceType: string
  authType: string
  authRef: string
  username: string
  clientId: string
  clientSecretRef: string
  tokenUrl: string
  scope: string
  header: string
  algorithm: string
  signHeader: string
  certRef: string
  keyRef: string
  caRef: string
  baseUrl: string
  allowedHosts: string
  driver: string
  dsnRef: string
  host: string
  port: string
  dbname: string
  user: string
  passRef: string
  sslMode: string
  bucket: string
  objectKey: string
  path: string
  csvFiles: string
  csvMode: string
  delimiter: string
  hasHeader: boolean
  encoding: string
  resource: string
  query: string
  table: string
  pagination: string
  pageSize: string
  cursorHeader: string
  cursorField: string
  recordsPath: string
  totalField: string
  schema: SchemaRow[]
  stages: StageRow[]
  targetTable: string
  identityRemote: string
  identityLocal: string
  strictUnknownFields: boolean
  mapping: MapRow[]
  references: string
  orphans: string
  encryptionOn: boolean
  encryptionKeyRef: string
  encryptionFields: string
  recordLevelSuccess: boolean
  hashIdentifiers: '' | 'true' | 'false'
  hashKeyRef: string
  retryMaxAttempts: string
  retryBackoff: string
}

export interface FormModel extends PerStreamFields {
  version: number
  name: string
  description: string
  multiStream: boolean
  streams: PerStreamFields[]
  activeStream: number
  pseudonym: Obj[]
}

export interface ValidationIssue {
  step: 0 | 1 | 2 | 3
  message: string
}

export const FIELD_TYPES = [
  'string', 'text', 'integer', 'decimal', 'float', 'boolean',
  'date', 'datetime', 'time', 'uuid', 'enum', 'json', 'binary',
]

export const TRANSFORMS = [
  '', 'identity', 'trim', 'upper', 'lower', 'default', 'coalesce',
  'enum-map', 'coerce', 'multiply', 'hash',
]

export const TRANSFORM_SUGGESTIONS = [
  'trim',
  'upper',
  'lower',
  'multiply(100)',
  'default(0)',
  'hash',
  'coerce',
  'identity',
]

export const STAGE_TYPES = [
  'filter', 'anonymize', 'dedupe', 'sort', 'derive', 'group', 'select',
]

export const ANONYMIZE_STRATEGIES = [
  'hash', 'mask', 'generalize', 'tokenize', 'suppress',
]

export const GENERALIZE_BUCKETS = [
  'year', 'month', 'decade', 'range', 'prefix',
]

export const AGGREGATE_OPS = [
  'count', 'sum', 'avg', 'min', 'max', 'first', 'last', 'collect', 'count_distinct',
]

export function defaultStage(type = 'filter'): StageRow {
  return {
    type,
    fields: type === 'anonymize'
      ? [{ name: '', strategy: 'mask', keyRef: '', maskChars: '2', preserve: '', bucket: 'year', drop: false }]
      : [],
    where: '',
    key: '',
    keep: 'first',
    by: '',
    order: 'asc',
    aggregates: type === 'group' ? [{ name: 'total', op: 'count', field: '' }] : [],
    name: '',
    expression: '',
    select: '',
  }
}

export function defaultModel(): FormModel {
  return {
    version: 1,
    name: '',
    description: '',
    multiStream: false,
    streams: [],
    activeStream: 0,
    streamName: '',
    csvFiles: '',
    csvMode: '',
    references: '',
    orphans: 'tolerate',
    sourceType: 'rest',
    authType: 'apikey',
    authRef: '',
    username: '',
    clientId: '',
    clientSecretRef: '',
    tokenUrl: '',
    scope: '',
    header: 'X-API-Key',
    algorithm: 'SHA256',
    signHeader: 'X-Signature',
    certRef: '',
    keyRef: '',
    caRef: '',
    baseUrl: '',
    allowedHosts: '',
    driver: 'postgres',
    dsnRef: '',
    host: '',
    port: '5432',
    dbname: '',
    user: '',
    passRef: '',
    sslMode: 'require',
    bucket: '',
    objectKey: '',
    path: '',
    delimiter: ',',
    hasHeader: true,
    encoding: '',
    resource: '',
    query: '',
    table: '',
    pagination: 'offset',
    pageSize: '500',
    cursorHeader: '',
    cursorField: '',
    recordsPath: '',
    totalField: '',
    schema: [],
    stages: [],
    targetTable: '',
    identityRemote: '',
    identityLocal: '',
    strictUnknownFields: true,
    mapping: [],
    encryptionOn: false,
    encryptionKeyRef: '',
    encryptionFields: '',
    recordLevelSuccess: false,
    hashIdentifiers: '',
    hashKeyRef: '',
    retryMaxAttempts: '3',
    retryBackoff: 'exponential',
    pseudonym: [],
  }
}

export function templateModel(kind: 'rest' | 'db' | 'csv'): FormModel {
  const base = defaultModel()
  if (kind === 'rest') {
    return {
      ...base,
      name: 'external-accounts',
      description: 'Read-only sync of customer accounts from REST API',
      sourceType: 'rest',
      authType: 'apikey',
      authRef: 'secret:ACCOUNTS_API_KEY',
      header: 'X-API-Key',
      baseUrl: 'https://api.example.com',
      resource: '/v1/accounts',
      pagination: 'offset',
      pageSize: '500',
      targetTable: 'stg_accounts',
      identityRemote: 'account_id',
      identityLocal: 'account_id',
      schema: [
        { name: 'account_id', type: 'string', required: true, key: 'natural', precision: '', scale: '', values: '', format: '' },
        { name: 'holder_name', type: 'string', required: true, key: '', precision: '', scale: '', values: '', format: '' },
        { name: 'status', type: 'enum', required: true, key: '', precision: '', scale: '', values: 'active, frozen, closed', format: '' },
        { name: 'balance', type: 'decimal', required: false, key: '', precision: '18', scale: '2', values: '', format: '' },
      ],
      mapping: [
        { remote: 'account_id', local: 'account_id', type: 'string', transform: '' },
        { remote: 'holder_name', local: 'holder_name', type: 'string', transform: 'trim' },
        { remote: 'status', local: 'status', type: 'enum', transform: '' },
        { remote: 'balance', local: 'balance_cents', type: 'integer', transform: 'multiply(100)' },
      ],
    }
  }
  if (kind === 'db') {
    return {
      ...base,
      name: 'crm-customers',
      description: 'Read-only snapshot of customers table from Postgres',
      sourceType: 'db',
      driver: 'postgres',
      dsnRef: 'secret:CRM_DB_DSN',
      table: 'customers',
      pagination: 'offset',
      pageSize: '500',
      targetTable: 'stg_customers',
      identityRemote: 'id',
      identityLocal: 'id',
      schema: [
        { name: 'id', type: 'string', required: true, key: 'natural', precision: '', scale: '', values: '', format: '' },
        { name: 'email', type: 'string', required: true, key: '', precision: '', scale: '', values: '', format: '' },
        { name: 'full_name', type: 'string', required: false, key: '', precision: '', scale: '', values: '', format: '' },
      ],
      mapping: [
        { remote: 'id', local: 'id', type: 'string', transform: '' },
        { remote: 'email', local: 'email', type: 'string', transform: 'lower' },
        { remote: 'full_name', local: 'full_name', type: 'string', transform: 'trim' },
      ],
    }
  }
  return {
    ...base,
    name: 'csv-products',
    description: 'Read-only ingest of product catalog CSV',
    sourceType: 'csv',
    bucket: 'uploads',
    objectKey: 'products.csv',
    delimiter: ',',
    hasHeader: true,
    pagination: 'none',
    pageSize: '',
    targetTable: 'stg_products',
    identityRemote: 'sku',
    identityLocal: 'sku',
    schema: [
      { name: 'sku', type: 'string', required: true, key: 'natural', precision: '', scale: '', values: '', format: '' },
      { name: 'title', type: 'string', required: true, key: '', precision: '', scale: '', values: '', format: '' },
      { name: 'price', type: 'decimal', required: false, key: '', precision: '12', scale: '2', values: '', format: '' },
    ],
    mapping: [
      { remote: 'sku', local: 'sku', type: 'string', transform: 'upper' },
      { remote: 'title', local: 'title', type: 'string', transform: 'trim' },
      { remote: 'price', local: 'price', type: 'decimal', transform: '' },
    ],
  }
}

export function validateModel(m: FormModel): ValidationIssue[] {
  const issues: ValidationIssue[] = []

  // Step 0: Source & Connection
  if (!m.name.trim()) {
    issues.push({ step: 0, message: 'Pipe name is required.' })
  }
  if (m.sourceType === 'rest') {
    if (!m.baseUrl.trim()) issues.push({ step: 0, message: 'REST base URL is required.' })
    if (!m.resource.trim()) issues.push({ step: 0, message: 'REST resource path is required.' })
    if (!m.authType) {
      issues.push({ step: 0, message: 'Choose a REST authentication type.' })
    } else if (['basic', 'bearer', 'apikey', 'hmac'].includes(m.authType) && !m.authRef.trim()) {
      issues.push({ step: 0, message: `Auth type "${m.authType}" requires a credential secret ref.` })
    } else if (
      m.authType === 'oauth2-client-credentials' &&
      (!m.clientId.trim() || !m.clientSecretRef.trim() || !m.tokenUrl.trim())
    ) {
      issues.push({ step: 0, message: 'OAuth2 requires Client ID, Client Secret ref, and Token URL.' })
    } else if (m.authType === 'mtls' && (!m.certRef.trim() || !m.keyRef.trim())) {
      issues.push({ step: 0, message: 'mTLS requires both Cert ref and Key ref.' })
    }
  } else if (m.sourceType === 'db') {
    if (!m.driver.trim()) issues.push({ step: 0, message: 'Database driver is required (e.g. postgres, sqlite3).' })
    if (!m.dsnRef.trim() && !m.host.trim()) issues.push({ step: 0, message: 'Provide a DSN secret ref or host connection parameters.' })
    if (!m.query.trim() && !m.table.trim()) issues.push({ step: 0, message: 'Provide a source table name or SQL query.' })
  } else if (m.sourceType === 'csv') {
    if (!m.path.trim() && (!m.bucket.trim() || !m.objectKey.trim())) {
      issues.push({ step: 0, message: 'CSV requires an S3 bucket + object key, or a local file path.' })
    }
  }

  // Step 1: Fields & Mapping
  if (!m.targetTable.trim()) {
    issues.push({ step: 1, message: 'Landing table name is required.' })
  }
  if (m.schema.length === 0) {
    issues.push({ step: 1, message: 'Add at least one field to define the schema and mapping.' })
  } else {
    if (m.schema.some((f) => !f.name.trim())) {
      issues.push({ step: 1, message: 'Every field must have a remote name.' })
    }
    const naturalCount = m.schema.filter((f) => f.key === 'natural').length
    if (naturalCount !== 1) {
      issues.push({ step: 1, message: 'Select exactly one field as the Natural Key.' })
    }
    const enumMissing = m.schema.find((f) => f.type === 'enum' && splitList(f.values).length === 0)
    if (enumMissing) {
      issues.push({ step: 1, message: `Enum field "${enumMissing.name || 'unnamed'}" requires allowed values.` })
    }
  }
  const groupStage = m.stages.find((st) => st.type === 'group')
  if (groupStage) {
    // Grouped pipes derive their composite primary key from the group-by fields,
    // so an explicit identity is optional (mirrors the backend's identityColumns).
    const byFields = splitList(groupStage.by)
    for (const key of byFields) {
      const mapped = m.mapping.find((mp) => mp.remote === key && mp.local.trim())
      if (!mapped) {
        issues.push({ step: 1, message: `Group key "${key}" needs a mapped local column.` })
      }
    }
    if (m.identityRemote.trim() || m.identityLocal.trim()) {
      const explicit = splitList(m.identityRemote)
      if (explicit.some((key) => !byFields.includes(key))) {
        issues.push({ step: 1, message: 'Explicit identity must be a subset of the group keys.' })
      }
    }
  } else if (!m.identityRemote.trim() || !m.identityLocal.trim()) {
    issues.push({ step: 1, message: 'Identity key mapping (remote & local) is required.' })
  }
  if (m.mapping.length === 0) {
    issues.push({ step: 1, message: 'Map at least one field to the landing table.' })
  } else if (m.mapping.some((f) => !f.remote.trim() || !f.local.trim())) {
    issues.push({ step: 1, message: 'Every mapped field requires both a remote name and local column.' })
  }

  // Step 2: Preprocessing (optional — validate any added stages)
  m.stages.forEach((st, idx) => {
    const label = `Stage #${idx + 1} (${st.type})`
    if (st.type === 'filter' && !st.where.trim()) {
      issues.push({ step: 2, message: `${label} requires a "where" filter expression.` })
    } else if (st.type === 'anonymize') {
      if (st.fields.length === 0 || st.fields.some((f) => !f.name.trim())) {
        issues.push({ step: 2, message: `${label} requires at least one field with a name.` })
      }
    } else if (st.type === 'dedupe' && splitList(st.key).length === 0) {
      issues.push({ step: 2, message: `${label} requires one or more key fields.` })
    } else if (st.type === 'sort' && splitList(st.by).length === 0) {
      issues.push({ step: 2, message: `${label} requires one or more "by" fields.` })
    } else if (st.type === 'derive' && (!st.name.trim() || !st.expression.trim())) {
      issues.push({ step: 2, message: `${label} requires both a derived field name and expression.` })
    } else if (st.type === 'group') {
      if (splitList(st.by).length === 0) {
        issues.push({ step: 2, message: `${label} requires at least one "group by" field.` })
      }
      if (st.aggregates.length === 0 || st.aggregates.some((a) => !a.name.trim())) {
        issues.push({ step: 2, message: `${label} requires at least one named aggregate.` })
      }
    } else if (st.type === 'select' && splitList(st.select).length === 0) {
      issues.push({ step: 2, message: `${label} requires at least one field to keep.` })
    }
  })

  // Step 3: Security & Policies (optional, validate only when enabled)
  if (m.encryptionOn) {
    if (!m.encryptionKeyRef.trim()) {
      issues.push({ step: 3, message: 'Encryption is enabled — provide an encryption key secret ref.' })
    }
    if (splitList(m.encryptionFields).length === 0) {
      issues.push({ step: 3, message: 'Encryption is enabled — select at least one column to encrypt.' })
    }
  }

  return issues
}

// captureStream snapshots every per-stream field from the form so switching
// streams never loses work. applyStream restores that snapshot into the form.
export function captureStream(m: FormModel): PerStreamFields {
  return {
    streamName: m.streamName,
    sourceType: m.sourceType, authType: m.authType, authRef: m.authRef,
    username: m.username, clientId: m.clientId, clientSecretRef: m.clientSecretRef,
    tokenUrl: m.tokenUrl, scope: m.scope, header: m.header, algorithm: m.algorithm,
    signHeader: m.signHeader, certRef: m.certRef, keyRef: m.keyRef, caRef: m.caRef,
    baseUrl: m.baseUrl, allowedHosts: m.allowedHosts, driver: m.driver,
    dsnRef: m.dsnRef, host: m.host, port: m.port, dbname: m.dbname, user: m.user,
    passRef: m.passRef, sslMode: m.sslMode, bucket: m.bucket, objectKey: m.objectKey,
    path: m.path, csvFiles: m.csvFiles, csvMode: m.csvMode, delimiter: m.delimiter,
    hasHeader: m.hasHeader, encoding: m.encoding, resource: m.resource, query: m.query,
    table: m.table, pagination: m.pagination, pageSize: m.pageSize,
    cursorHeader: m.cursorHeader, cursorField: m.cursorField, recordsPath: m.recordsPath,
    totalField: m.totalField, schema: m.schema, stages: m.stages,
    targetTable: m.targetTable, identityRemote: m.identityRemote,
    identityLocal: m.identityLocal, strictUnknownFields: m.strictUnknownFields,
    mapping: m.mapping, references: m.references, orphans: m.orphans,
    encryptionOn: m.encryptionOn, encryptionKeyRef: m.encryptionKeyRef,
    encryptionFields: m.encryptionFields, recordLevelSuccess: m.recordLevelSuccess,
    hashIdentifiers: m.hashIdentifiers, hashKeyRef: m.hashKeyRef,
    retryMaxAttempts: m.retryMaxAttempts, retryBackoff: m.retryBackoff,
  }
}

export function applyStream(m: FormModel, s: PerStreamFields): FormModel {
  return { ...m, ...s }
}

export function parseReferences(v: string): Obj[] {
  return splitList(v).map((part) => {
    const [table = '', key = '', parentKey = ''] = part.split(':').map((x) => x.trim())
    const ref: Obj = { table, key }
    if (parentKey) ref.parentKey = parentKey
    return ref
  }).filter((r) => r.table && r.key)
}

export function referencesString(refs: any): string {
  return arr(refs).map((r) => {
    const o = obj(r)
    return [o.table, o.key, o.parentKey].filter(Boolean).map(str).join(':')
  }).filter(Boolean).join(', ')
}

function streamToForm(stream: Obj, root: Obj): PerStreamFields {
  const synthetic: Obj = {
    version: 1,
    name: str(stream.name),
    source: obj(stream.source),
    schema: obj(stream.schema),
    mapping: obj(stream.mapping),
    policy: Object.keys(obj(stream.policy)).length ? obj(stream.policy) : obj(root.policy),
    pipeline: obj(stream.pipeline),
  }
  const fm = fromDefinition(synthetic)
  return { ...captureStream(fm), streamName: str(stream.name) }
}

export function fromDefinition(def: Obj): FormModel {
  const m = defaultModel()
  const source = obj(def.source)
  const auth = obj(source.auth)
  const conn = obj(source.connection)
  const pull = obj(source.pull)
  const schema = obj(def.schema)
  const pipeline = obj(def.pipeline)
  const mapping = obj(def.mapping)
  const policy = obj(def.policy)
  const encryption = obj(policy.encryption)
  const audit = obj(policy.audit)
  const retry = obj(policy.retry)
  const hash = audit.hashIdentifiers

  m.version = num(def.version) || 1
  m.name = str(def.name)
  m.description = str(def.description)
  m.sourceType = str(source.type) || 'rest'
  m.authType = str(auth.type)
  m.authRef = str(auth.ref)
  m.username = str(auth.username)
  m.clientId = str(auth.clientId)
  m.clientSecretRef = str(auth.clientSecretRef)
  m.tokenUrl = str(auth.tokenUrl)
  m.scope = str(auth.scope)
  m.header = str(auth.header)
  m.algorithm = str(auth.algorithm)
  m.signHeader = str(auth.signHeader)
  m.certRef = str(auth.certRef)
  m.keyRef = str(auth.keyRef)
  m.caRef = str(auth.caRef)
  m.baseUrl = str(conn.baseUrl)
  m.allowedHosts = arr(conn.allowedHosts).map(str).join(', ')
  m.driver = str(conn.driver)
  m.dsnRef = str(conn.dsnRef)
  m.host = str(conn.host)
  m.port = intStr(conn.port)
  m.dbname = str(conn.dbname)
  m.user = str(conn.user)
  m.passRef = str(conn.passRef)
  m.sslMode = str(conn.sslMode)
  m.bucket = str(conn.bucket)
  m.objectKey = str(conn.key)
  m.path = str(conn.path)
  m.csvFiles = arr(conn.files).map(str).join(', ')
  m.csvMode = str(conn.mode)
  m.delimiter = str(conn.delimiter)
  m.hasHeader = bool(conn.hasHeader)
  m.encoding = str(conn.encoding)
  m.resource = str(pull.resource)
  m.query = str(pull.query)
  m.table = str(pull.table)
  m.pagination = str(pull.pagination) || 'none'
  m.pageSize = intStr(pull.pageSize)
  m.cursorHeader = str(pull.cursorHeader)
  m.cursorField = str(pull.cursorField)
  m.recordsPath = str(pull.recordsPath)
  m.totalField = str(pull.totalField)
  m.references = referencesString(obj(mapping).references)
  m.orphans = str(def.orphans) || 'tolerate'
  m.streamName = str(def.name)

  m.schema = arr(schema.fields).map((f: any) => {
    const field = obj(f)
    return {
      name: str(field.name),
      type: str(field.type) || 'string',
      required: bool(field.required),
      key: str(field.key),
      precision: intStr(field.precision),
      scale: intStr(field.scale),
      values: arr(field.values).map(str).join(', '),
      format: str(field.format),
    }
  })

  m.stages = arr(pipeline.stages).map((s: any) => {
    const st = obj(s)
    return {
      type: str(st.type) || 'filter',
      fields: arr(st.fields).map((af: any) => {
        const f = obj(af)
        return {
          name: str(f.name),
          strategy: str(f.strategy) || 'mask',
          keyRef: str(f.keyRef),
          maskChars: intStr(f.maskChars),
          preserve: str(f.preserve),
          bucket: str(f.bucket),
          drop: bool(f.drop),
        }
      }),
      where: str(st.where),
      key: refStr(st.key),
      keep: str(st.keep) || 'first',
      by: refStr(st.by),
      order: str(st.order) || 'asc',
      aggregates: arr(st.aggregates).map((ag: any) => {
        const a = obj(ag)
        return {
          name: str(a.name),
          op: str(a.op) || 'count',
          field: str(a.field),
        }
      }),
      name: str(st.name),
      expression: str(st.expression),
      select: refStr(st.select),
    }
  })

  m.targetTable = str(obj(mapping.target).table)
  m.identityRemote = refStr(obj(mapping.identity).remote)
  m.identityLocal = refStr(obj(mapping.identity).local)
  m.strictUnknownFields = bool(mapping.strictUnknownFields)
  m.mapping = arr(mapping.fields).map((f: any) => {
    const field = obj(f)
    return {
      remote: refStr(field.remote),
      local: str(field.local),
      type: str(field.type) || 'string',
      transform: str(field.transform),
    }
  })

  m.encryptionKeyRef = str(encryption.keyRef)
  m.encryptionFields = arr(encryption.fields).map(str).join(', ')
  m.encryptionOn = m.encryptionFields.length > 0 || m.encryptionKeyRef.length > 0
  m.recordLevelSuccess = bool(audit.recordLevelSuccess)
  m.hashIdentifiers = hash === true ? 'true' : hash === false ? 'false' : ''
  m.hashKeyRef = str(audit.hashKeyRef)
  m.retryMaxAttempts = intStr(retry.maxAttempts)
  m.retryBackoff = str(retry.backoff) || 'exponential'
  m.pseudonym = arr(policy.pseudonym)
  if (arr(def.streams).length > 0) {
    m.multiStream = true
    m.streams = arr(def.streams).map((raw) => streamToForm(obj(raw), def))
    m.activeStream = 0
    Object.assign(m, m.streams[0])
  }
  return m
}

function serializeStage(s: StageRow): Obj {
  const out: Obj = { type: s.type }
  switch (s.type) {
    case 'anonymize':
      out.fields = s.fields.map((f) => ({
        name: f.name,
        strategy: f.strategy,
        keyRef: f.keyRef,
        maskChars: Number(f.maskChars) || 0,
        preserve: f.preserve,
        bucket: f.bucket,
        drop: f.drop,
      }))
      break
    case 'filter':
      out.where = s.where
      break
    case 'dedupe':
      out.key = toFieldRef(s.key)
      out.keep = s.keep || 'first'
      break
    case 'sort':
      out.by = toFieldRef(s.by)
      out.order = s.order || 'asc'
      break
    case 'derive':
      out.name = s.name
      out.expression = s.expression
      break
    case 'group':
      out.by = toFieldRef(s.by)
      out.aggregates = s.aggregates.map((a) => ({
        name: a.name,
        op: a.op,
        field: a.field,
      }))
      break
    case 'select':
      out.select = toFieldRef(s.select)
      break
  }
  return out
}

// toDefinition emits the exact JSON shape ParseDefinition accepts.
function legacyDefinition(m: FormModel): Obj {
  const auth: Obj = {
    ref: m.authRef, type: m.authType, username: m.username,
    clientId: m.clientId, clientSecretRef: m.clientSecretRef,
    tokenUrl: m.tokenUrl, scope: m.scope, header: m.header,
    algorithm: m.algorithm, signHeader: m.signHeader,
    certRef: m.certRef, keyRef: m.keyRef, caRef: m.caRef,
  }
  const connection: Obj = {
    baseUrl: m.baseUrl,
    allowedHosts: splitList(m.allowedHosts),
    driver: m.driver, dsnRef: m.dsnRef, host: m.host,
    port: Number(m.port) || 0, dbname: m.dbname, user: m.user,
    passRef: m.passRef, sslMode: m.sslMode,
    bucket: m.bucket, key: m.objectKey, path: m.path,
    files: splitList(m.csvFiles), mode: m.csvMode,
    delimiter: m.delimiter, hasHeader: m.hasHeader, encoding: m.encoding,
  }
  const pull: Obj = {
    resource: m.resource, query: m.query, table: m.table,
    pagination: m.pagination, pageSize: Number(m.pageSize) || 0,
    cursorHeader: m.cursorHeader, cursorField: m.cursorField,
    recordsPath: m.recordsPath, totalField: m.totalField,
  }
  const def: Obj = {
    version: m.version,
    name: m.name,
    description: m.description,
    source: { type: m.sourceType, auth, connection, pull },
    schema: {
      fields: m.schema.map((f) => ({
        name: f.name, type: f.type, required: f.required, key: f.key,
        precision: Number(f.precision) || 0, scale: Number(f.scale) || 0,
        values: splitList(f.values), format: f.format,
      })),
    },
    mapping: {
      target: { table: m.targetTable },
      identity: { remote: toFieldRef(m.identityRemote), local: toFieldRef(m.identityLocal) },
      strictUnknownFields: m.strictUnknownFields,
      fields: m.mapping.map((f) => ({
        remote: toFieldRef(f.remote), local: f.local, type: f.type, transform: f.transform,
      })),
      references: parseReferences(m.references),
    },
    policy: {
      encryption: {
        keyRef: m.encryptionOn ? m.encryptionKeyRef : '',
        fields: m.encryptionOn ? splitList(m.encryptionFields) : [],
      },
      audit: {
        recordLevelSuccess: m.recordLevelSuccess,
        hashIdentifiers: m.hashIdentifiers === '' ? null : m.hashIdentifiers === 'true',
        hashKeyRef: m.hashKeyRef,
      },
      retry: { maxAttempts: Number(m.retryMaxAttempts) || 0, backoff: m.retryBackoff },
    },
  }
  if (m.stages.length > 0) {
    def.pipeline = { stages: m.stages.map(serializeStage) }
  }
  return def
}

// toDefinition emits either the legacy single-source shape or a stream list.
// Every stream is built from its own snapshot, so all steps stay per-source.
export function toDefinition(m: FormModel): Obj {
  const def = legacyDefinition(m)
  if (m.multiStream && m.streams.length > 0) {
    // Guided forms (including preprocessing helpers) edit the live flat fields
    // directly, so always fold the active stream's current state into its
    // snapshot before emitting the definition.
    const streams = m.streams.map((stream, i) =>
      i === m.activeStream ? captureStream(m) : stream,
    )
    def.streams = streams.map((stream) => {
      const one = legacyDefinition(applyStream(m, stream))
      const out: Obj = {
        name: stream.streamName || one.name,
        source: one.source,
        schema: one.schema,
        mapping: one.mapping,
      }
      if (one.pipeline) out.pipeline = one.pipeline
      if (stream.orphans && stream.orphans !== 'tolerate') out.orphans = stream.orphans
      return out
    })
    delete def.source
    delete def.schema
    delete def.mapping
    delete def.pipeline
    def.policy = { pseudonym: m.pseudonym }
  }
  if (m.pseudonym.length > 0) def.policy.pseudonym = m.pseudonym
  return def
}
