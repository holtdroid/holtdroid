export interface Schema {
  $ref?: string
  type?: string
  format?: string
  title?: string
  description?: string
  properties?: Record<string, Schema>
  required?: string[]
  items?: Schema
  additionalProperties?: boolean | Schema
  enum?: unknown[]
  const?: unknown
  default?: unknown
  examples?: unknown[]
  oneOf?: Schema[]
  anyOf?: Schema[]
  allOf?: Schema[]
  minimum?: number
  maximum?: number
  minLength?: number
  maxLength?: number
  minItems?: number
  maxItems?: number
  pattern?: string
  readOnly?: boolean
  deprecated?: boolean
}

interface RawParameter {
  in: string
  name: string
  required?: boolean
  description?: string
  schema?: Schema
}

interface RawMedia {
  schema?: Schema
  encoding?: Record<string, { contentType?: string }>
}

interface RawHeader {
  description?: string
  schema?: Schema
}

interface RawResponse {
  description?: string
  content?: Record<string, RawMedia>
  headers?: Record<string, RawHeader>
}

interface RawOperation {
  operationId?: string
  summary?: string
  description?: string
  deprecated?: boolean
  parameters?: RawParameter[]
  requestBody?: { required?: boolean; content?: Record<string, RawMedia> }
  responses?: Record<string, RawResponse>
}

export interface OpenAPIDoc {
  openapi: string
  info: { title: string; version: string }
  paths: Record<string, Partial<Record<string, RawOperation>>>
  components?: { schemas?: Record<string, Schema> }
}

export type Method = "get" | "post" | "put" | "patch" | "delete"

export const METHODS: readonly Method[] = ["get", "post", "put", "patch", "delete"]

export interface Param {
  name: string
  in: string
  required: boolean
  description: string
  schema: Schema
}

export interface Body {
  contentType: string
  required: boolean
  schema: Schema
  encoding: Record<string, string>
}

export interface Header {
  name: string
  description: string
  schema: Schema
}

export interface Reply {
  status: string
  description: string
  contentType: string
  contentTypes: string[]
  schema: Schema | undefined
  headers: Header[]
  error: boolean
}

export interface Note {
  blocked: boolean
  text: string
  link?: { href: string; label: string }
}

export interface Operation {
  id: string
  anchor: string
  method: Method
  path: string
  title: string
  description: string
  deprecated: boolean
  stream: boolean
  params: Param[]
  body: Body | undefined
  replies: Reply[]
  notes: Note[]
  curl: string
}

export interface Group {
  id: string
  title: string
  ops: Operation[]
}

export interface NamedSchema {
  name: string
  anchor: string
  schema: Schema
  usedBy: Operation[]
}

export interface ApiModel {
  title: string
  version: string
  openapi: string
  prefix: string
  groups: Group[]
  schemas: NamedSchema[]
  count: number
  methods: Record<Method, number>
}

export interface ModelOptions {
  prefix: string
  base: string
  order: readonly string[]
  titles: Record<string, string>
  notes?: (method: Method, path: string) => Note[]
  isPublic?: (path: string) => boolean
}

const ACRONYMS: Record<string, string> = {
  adb: "ADB",
  api: "API",
  apk: "APK",
  ca: "CA",
  cdp: "CDP",
  devtools: "DevTools",
  dns: "DNS",
  har: "HAR",
  ip: "IP",
  mcp: "MCP",
  mitm: "MITM",
  ssh: "SSH",
  ui: "UI",
  url: "URL",
  webdriver: "WebDriver",
  webview: "WebView",
  webviews: "WebViews",
}

function splitCaps(word: string): string[] {
  if (word.length < 4 || word !== word.toUpperCase() || ACRONYMS[word.toLowerCase()]) return [word]
  for (let i = word.length - 2; i >= 2; i--) {
    const head = word.slice(0, i)
    const tail = word.slice(i)
    if (ACRONYMS[head.toLowerCase()] && (ACRONYMS[tail.toLowerCase()] || splitCaps(tail).length > 1)) {
      return [head, ...splitCaps(tail)]
    }
  }
  return [word]
}

export function humanize(id: string): string {
  const parts = (id.match(/[A-Z]+(?![a-z])|[A-Z]?[a-z]+|\d+/g) ?? [id]).flatMap(splitCaps)
  const words: string[] = []
  for (const part of parts) {
    const prev = words.at(-1)
    if (prev && ACRONYMS[(prev + part).toLowerCase()]) words[words.length - 1] = prev + part
    else words.push(part)
  }
  return words
    .map((w, i) => {
      const known = ACRONYMS[w.toLowerCase()]
      if (known) return known
      if (w.length > 1 && w === w.toUpperCase()) return w
      const lower = w.toLowerCase()
      return i === 0 ? lower.charAt(0).toUpperCase() + lower.slice(1) : lower
    })
    .join(" ")
}

export function refName(ref: string): string {
  return ref.slice(ref.lastIndexOf("/") + 1)
}

export function schemaAnchor(name: string): string {
  return `schema-${name}`
}

export function groupOf(path: string, prefix: string): string {
  const rest = path.startsWith(prefix) ? path.slice(prefix.length) : path
  return rest.split("/").find(Boolean) ?? "root"
}

export function groupTitle(id: string, titles: Record<string, string>): string {
  const title = titles[id]
  if (title) return title
  const words = id.split("-").map((w) => ACRONYMS[w] ?? w)
  const first = words[0] ?? id
  return [first.charAt(0).toUpperCase() + first.slice(1), ...words.slice(1)].join(" ")
}

export function firstSentence(text: string): string {
  const m = text.match(/^(.+?[.!?])(\s|$)/)
  return (m?.[1] ?? text).trim()
}

export function typeLabel(s: Schema | undefined): string {
  if (!s) return "any"
  if (s.$ref) return refName(s.$ref)
  if (s.const !== undefined) return JSON.stringify(s.const)
  if (s.title && (s.type === "object" || !s.type)) return s.title
  const union = s.oneOf ?? s.anyOf
  if (union) return union.map(typeLabel).join(" | ")
  if (s.allOf) return s.allOf.map(typeLabel).join(" & ")
  if (s.type === "array") {
    const inner = typeLabel(s.items)
    return inner.includes(" ") ? `(${inner})[]` : `${inner}[]`
  }
  if (s.type === "object" && !s.properties && s.additionalProperties && typeof s.additionalProperties === "object") {
    return `map<string, ${typeLabel(s.additionalProperties)}>`
  }
  return s.type ?? "any"
}

export function innerRef(s: Schema | undefined): string | undefined {
  if (!s) return undefined
  if (s.$ref) return refName(s.$ref)
  if (s.type === "array") return innerRef(s.items)
  if (typeof s.additionalProperties === "object") return innerRef(s.additionalProperties)
  return undefined
}

export function enumValues(s: Schema | undefined): unknown[] {
  return s?.enum ?? s?.items?.enum ?? []
}

export function pathParts(path: string): { text: string; param: boolean }[] {
  return path
    .split(/(\{[^}]+\})/)
    .filter(Boolean)
    .map((text) => ({ text, param: text.startsWith("{") }))
}

export function constraints(s: Schema): string[] {
  const out: string[] = []
  if (s.format) out.push(s.format)
  if (s.minimum !== undefined && s.maximum !== undefined) out.push(`${s.minimum}–${s.maximum}`)
  else if (s.minimum !== undefined) out.push(`≥ ${s.minimum}`)
  else if (s.maximum !== undefined) out.push(`≤ ${s.maximum}`)
  const range = (label: string, min: number | undefined, max: number | undefined) => {
    if (min !== undefined && max !== undefined) out.push(`${label} ${min}–${max}`)
    else if (min !== undefined) out.push(`${label} ≥ ${min}`)
    else if (max !== undefined) out.push(`${label} ≤ ${max}`)
  }
  range("length", s.minLength, s.maxLength)
  range("items", s.minItems, s.maxItems)
  if (s.pattern) out.push(`/${s.pattern}/`)
  if (s.default !== undefined) out.push(`default ${JSON.stringify(s.default)}`)
  if (s.readOnly) out.push("read-only")
  return out
}

export function resolve(s: Schema | undefined, schemas: Record<string, Schema>): Schema | undefined {
  if (!s?.$ref) return s
  return schemas[refName(s.$ref)]
}

export function isExpandable(s: Schema | undefined): boolean {
  if (!s || s.$ref) return false
  if (s.properties && Object.keys(s.properties).length > 0) return true
  if (s.type === "array") return isExpandable(s.items)
  return Boolean((s.oneOf ?? s.anyOf)?.some((u) => !u.$ref))
}

export function example(
  s: Schema | undefined,
  schemas: Record<string, Schema>,
  depth = 0,
  seen = new Set<string>(),
): unknown {
  if (!s) return {}
  if (s.$ref) {
    const name = refName(s.$ref)
    if (seen.has(name) || depth > 4) return {}
    return example(schemas[name], schemas, depth + 1, new Set([...seen, name]))
  }
  if (s.examples?.length) return s.examples[0]
  if (s.default !== undefined) return s.default
  if (s.const !== undefined) return s.const
  if (s.enum?.length) return s.enum[0]
  const union = s.oneOf ?? s.anyOf
  if (union?.[0]) return example(union[0], schemas, depth + 1, seen)
  switch (s.type) {
    case "object": {
      const out: Record<string, unknown> = {}
      const required = new Set(s.required ?? [])
      for (const [name, prop] of Object.entries(s.properties ?? {})) {
        if (required.has(name) && !prop.readOnly) out[name] = example(prop, schemas, depth + 1, seen)
      }
      return out
    }
    case "array":
      return []
    case "integer":
    case "number":
      return s.minimum ?? 0
    case "boolean":
      return false
    case "string":
      if (s.format === "date-time") return "2026-01-01T00:00:00Z"
      if (s.format === "uri") return "https://example.com"
      return "string"
    default:
      return null
  }
}

function shellQuote(text: string): string {
  return `'${text.replaceAll("'", "'\\''")}'`
}

const SHELL_VARS: Record<string, string> = { provider: "P", id: "ID", session: "ID" }

export function shellVar(param: string): string {
  return (
    SHELL_VARS[param] ??
    param
      .replace(/([a-z0-9])([A-Z])/g, "$1_$2")
      .replace(/\W+/g, "_")
      .toUpperCase()
  )
}

const EXTENSIONS: Record<string, string> = {
  "application/vnd.android.package-archive": "apk",
  "application/x-pem-file": "pem",
  "application/zstd": "tar.zst",
  "image/jpeg": "jpg",
  "image/png": "png",
}

function isTextual(contentType: string): boolean {
  return contentType === "" || contentType.includes("json") || contentType.startsWith("text/")
}

function formFile(field: string, contentType: string | undefined, path: string): string {
  const first = contentType?.split(",")[0]?.trim() ?? ""
  if (path.endsWith("/uploads")) return "app.apk"
  if (first.startsWith("image/")) return `${field}.png`
  if (first.startsWith("audio/") || first.startsWith("video/")) return `${field}.mp4`
  return `${field}.bin`
}

export interface CurlInput {
  method: Method
  path: string
  body: Body | undefined
  params: Param[]
  replies: Reply[]
  stream: boolean
  auth: boolean
}

export function curl(op: CurlInput, base: string, schemas: Record<string, Schema>): string {
  const path = op.path.replace(/\{([^}]+)\}/g, (_, name: string) => `\${${shellVar(name)}}`)
  const query = op.params
    .filter((p) => p.in === "query" && p.required)
    .map((p) => `${p.name}=${encodeURIComponent(String(example(p.schema, schemas)))}`)
  const url = `${base}${path}${query.length ? `?${query.join("&")}` : ""}`
  const ok = op.replies.find((r) => !r.error)
  const flags = [op.stream ? "-sN" : "-s"]
  if (op.method !== "get") flags.push(`-X ${op.method.toUpperCase()}`)
  if (ok && !isTextual(ok.contentType) && !op.stream) {
    flags.push(ok.contentTypes.length > 1 ? "-o out" : `-o out.${EXTENSIONS[ok.contentType] ?? "bin"}`)
  }
  const lines = [`curl ${flags.join(" ")} "${url}"`]
  if (op.auth) lines.push(`-H "Authorization: Bearer $HOLTDROID_TOKEN"`)
  if (op.body?.contentType === "application/json") {
    lines.push(`-H 'Content-Type: application/json'`)
    lines.push(`-d ${shellQuote(JSON.stringify(example(op.body.schema, schemas)))}`)
  } else if (op.body?.contentType === "multipart/form-data") {
    const target = resolve(op.body.schema, schemas) ?? {}
    for (const name of target.required ?? []) {
      const prop = target.properties?.[name] ?? {}
      if (prop.format === "binary") lines.push(`-F ${name}=@${formFile(name, op.body.encoding[name], op.path)}`)
      else
        lines.push(`--form-string ${shellQuote(`${name}=${name === "frame" ? "{}" : String(example(prop, schemas))}`)}`)
    }
  } else if (op.body) {
    lines.push(`-H 'Content-Type: ${op.body.contentType}' --data-binary @body`)
  }
  return lines.join(" \\\n  ")
}

function pickContent(content: Record<string, RawMedia> | undefined): [string, RawMedia] | undefined {
  const entries = Object.entries(content ?? {})
  return entries.find(([type]) => type === "application/json") ?? entries[0]
}

function collectRefs(s: Schema | undefined, out: Set<string>, schemas: Record<string, Schema>): void {
  if (!s) return
  if (s.$ref) {
    const name = refName(s.$ref)
    if (out.has(name)) return
    out.add(name)
    collectRefs(schemas[name], out, schemas)
    return
  }
  for (const p of Object.values(s.properties ?? {})) collectRefs(p, out, schemas)
  collectRefs(s.items, out, schemas)
  if (typeof s.additionalProperties === "object") collectRefs(s.additionalProperties, out, schemas)
  for (const u of [...(s.oneOf ?? []), ...(s.anyOf ?? []), ...(s.allOf ?? [])]) collectRefs(u, out, schemas)
}

export function buildModel(doc: OpenAPIDoc, opts: ModelOptions): ApiModel {
  const schemas = doc.components?.schemas ?? {}
  const groups = new Map<string, Group>()
  const usage = new Map<string, Operation[]>()
  const methods = Object.fromEntries(METHODS.map((m) => [m, 0])) as Record<Method, number>
  const seenIds = new Set<string>()

  for (const [path, item] of Object.entries(doc.paths)) {
    for (const method of METHODS) {
      const raw = item[method]
      if (!raw) continue
      let id = raw.operationId ?? `${method}${path.replace(/\W+/g, "-")}`
      while (seenIds.has(id)) id = `${id}-${method}`
      seenIds.add(id)

      const reqContent = pickContent(raw.requestBody?.content)
      const body: Body | undefined = reqContent
        ? {
            contentType: reqContent[0],
            required: raw.requestBody?.required ?? false,
            schema: reqContent[1].schema ?? {},
            encoding: Object.fromEntries(
              Object.entries(reqContent[1].encoding ?? {}).map(([k, v]) => [k, v.contentType ?? ""]),
            ),
          }
        : undefined
      const replies: Reply[] = Object.entries(raw.responses ?? {}).map(([status, r]) => {
        const c = pickContent(r.content)
        return {
          status,
          description: r.description ?? "",
          contentType: c?.[0] ?? "",
          contentTypes: Object.keys(r.content ?? {}),
          schema: c?.[1].schema,
          headers: Object.entries(r.headers ?? {}).map(([name, h]) => ({
            name,
            description: h.description ?? h.schema?.description ?? "",
            schema: h.schema ?? {},
          })),
          error: status === "default" || status.startsWith("4") || status.startsWith("5"),
        }
      })
      const description = raw.description ?? ""
      const params: Param[] = (raw.parameters ?? []).map((p) => ({
        name: p.name,
        in: p.in,
        required: p.required ?? p.in === "path",
        description: p.description ?? "",
        schema: p.schema ?? {},
      }))
      const stream = replies.some((r) => r.contentType === "text/event-stream")
      const auth = !(opts.isPublic?.(path) ?? false)
      const op: Operation = {
        id,
        anchor: `op-${id}`,
        method,
        path,
        title: raw.summary ?? humanize(id),
        description,
        deprecated: raw.deprecated ?? false,
        stream,
        params,
        body,
        replies,
        notes: opts.notes?.(method, path) ?? [],
        curl: curl({ method, path, body, params, replies, stream, auth }, opts.base, schemas),
      }
      methods[method]++

      const gid = groupOf(path, opts.prefix)
      const group = groups.get(gid) ?? { id: gid, title: groupTitle(gid, opts.titles), ops: [] }
      group.ops.push(op)
      groups.set(gid, group)

      const refs = new Set<string>()
      for (const p of op.params) collectRefs(p.schema, refs, schemas)
      collectRefs(body?.schema, refs, schemas)
      for (const r of replies) if (!r.error) collectRefs(r.schema, refs, schemas)
      for (const name of refs) usage.set(name, [...(usage.get(name) ?? []), op])
    }
  }

  const rank = (id: string) => {
    const i = opts.order.indexOf(id)
    return i === -1 ? opts.order.length : i
  }
  const sorted = [...groups.values()].sort((a, b) => rank(a.id) - rank(b.id) || a.title.localeCompare(b.title))
  for (const g of sorted) {
    g.ops.sort((a, b) => a.path.localeCompare(b.path) || METHODS.indexOf(a.method) - METHODS.indexOf(b.method))
  }

  return {
    title: doc.info.title,
    version: doc.info.version,
    openapi: doc.openapi,
    prefix: opts.prefix,
    groups: sorted,
    schemas: Object.keys(schemas)
      .sort((a, b) => a.localeCompare(b))
      .map((name) => ({
        name,
        anchor: schemaAnchor(name),
        schema: schemas[name] ?? {},
        usedBy: usage.get(name) ?? [],
      })),
    count: sorted.reduce((n, g) => n + g.ops.length, 0),
    methods,
  }
}
