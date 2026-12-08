// Form model for the pipe-definition wizard. It mirrors PipeDefinition but keeps
// every value as a string/boolean so uncontrolled inputs are simple; conversion
// to/from the JSON shape happens at the edges.

type Obj = Record<string, any>

const obj = (v: any): Obj => (v && typeof v === 'object' && !Array.isArray(v) ? v : {})
const str = (v: any): string => (typeof v === 'string' ? v : v == null ? '' : String(v))
const bool = (v: any): boolean => v === true
const num = (v: any): number => (typeof v === 'number' && Number.isFinite(v) ? v : Number(v) || 0)
const arr = (v: any): any[] => (Array.isArray(v) ? v : [])
const intStr = (v: any): string => (v == null || v === 0 ? '' : String(v))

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

export interface FormModel {
  version: number
  name: string
  description: string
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
  schema: SchemaRow[]
  targetTable: string
  identityRemote: string
  identityLocal: string
  strictUnknownFields: boolean
  mapping: MapRow[]
  encryptionOn: boolean
  encryptionKeyRef: string
  encryptionFields: string
  recordLevelSuccess: boolean
  hashIdentifiers: '' | 'true' | 'false'
  hashKeyRef: string
  retryMaxAttempts: string
  retryBackoff: string
}

export const FIELD_TYPES = [
  'string', 'text', 'integer', 'decimal', 'float', 'boolean',
  'date', 'datetime', 'time', 'uuid', 'enum', 'json', 'binary',
]

export const TRANSFORMS = [
  '', 'identity', 'trim', 'upper', 'lower', 'default', 'coalesce',
  'enum-map', 'coerce', 'multiply', 'hash',
]

export function defaultModel(): FormModel {
  return {
    version: 1,
    name: '',
    description: '',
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
    schema: [],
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
    retryMaxAttempts: '1',
    retryBackoff: 'exponential',
  }
}

const splitList = (v: string): string[] =>
  v.split(',').map((s) => s.trim()).filter((s) => s.length > 0)

export function fromDefinition(def: Obj): FormModel {
  const m = defaultModel()
  const source = obj(def.source)
  const auth = obj(source.auth)
  const conn = obj(source.connection)
  const pull = obj(source.pull)
  const schema = obj(def.schema)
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

  m.targetTable = str(obj(mapping.target).table)
  m.identityRemote = str(obj(mapping.identity).remote)
  m.identityLocal = str(obj(mapping.identity).local)
  m.strictUnknownFields = bool(mapping.strictUnknownFields)
  m.mapping = arr(mapping.fields).map((f: any) => {
    const field = obj(f)
    return {
      remote: str(field.remote), local: str(field.local),
      type: str(field.type) || 'string', transform: str(field.transform),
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
  return m
}

// toDefinition emits the exact JSON shape ParseDefinition accepts.
export function toDefinition(m: FormModel): Obj {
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
    delimiter: m.delimiter, hasHeader: m.hasHeader, encoding: m.encoding,
  }
  const pull: Obj = {
    resource: m.resource, query: m.query, table: m.table,
    pagination: m.pagination, pageSize: Number(m.pageSize) || 0,
    cursorHeader: m.cursorHeader, cursorField: m.cursorField,
  }
  return {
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
      identity: { remote: m.identityRemote, local: m.identityLocal },
      strictUnknownFields: m.strictUnknownFields,
      fields: m.mapping.map((f) => ({
        remote: f.remote, local: f.local, type: f.type, transform: f.transform,
      })),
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
}
