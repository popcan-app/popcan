export type HttpStatusClass = "pending" | "failed" | "info" | "success" | "redirect" | "client" | "server"

export const httpStatusClasses: readonly HttpStatusClass[] = [
  "success",
  "redirect",
  "client",
  "server",
  "failed",
  "pending",
  "info",
]

export const httpStatusTextClass: Record<HttpStatusClass, string> = {
  pending: "text-muted-foreground",
  failed: "text-danger",
  info: "text-muted-foreground",
  success: "text-ok",
  redirect: "text-primary",
  client: "text-warn",
  server: "text-danger",
}

export const httpMethods: readonly string[] = ["GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"]

export interface TrafficFlow {
  id: string
  method: string
  host: string
  path: string
  status: number | null
  failed?: boolean
  size: number | null
  durationMs: number | null
  startedAt: number
}

export interface TrafficFilter {
  methods: readonly string[]
  statuses: readonly HttpStatusClass[]
  host: string
}

export const emptyTrafficFilter: TrafficFilter = { methods: [], statuses: [], host: "" }

const maxQueryLength = 256

export function httpStatusClassOf(status: number | null, failed = false): HttpStatusClass {
  if (failed) return "failed"
  if (status === null || !Number.isFinite(status)) return "pending"
  const code = Math.floor(status)
  if (code >= 100 && code < 200) return "info"
  if (code >= 200 && code < 300) return "success"
  if (code >= 300 && code < 400) return "redirect"
  if (code >= 400 && code < 500) return "client"
  if (code >= 500 && code < 600) return "server"
  return "failed"
}

function lowerAscii(value: string): string {
  let out = ""
  for (let index = 0; index < value.length; index += 1) {
    const code = value.charCodeAt(index)
    out += code >= 65 && code <= 90 ? String.fromCharCode(code + 32) : value[index]
  }
  return out
}

export function normalizeHostQuery(query: string): string {
  return lowerAscii(query.slice(0, maxQueryLength).trim())
}

export function isFilterActive(filter: TrafficFilter): boolean {
  return filter.methods.length > 0 || filter.statuses.length > 0 || normalizeHostQuery(filter.host) !== ""
}

export function filterFlows<F extends TrafficFlow>(flows: readonly F[], filter: TrafficFilter): F[] {
  const methods = new Set(filter.methods.map((method) => method.toUpperCase()))
  const statuses = new Set(filter.statuses)
  const query = normalizeHostQuery(filter.host)
  return flows.filter((flow) => {
    if (methods.size > 0 && !methods.has(flow.method.toUpperCase())) return false
    if (statuses.size > 0 && !statuses.has(httpStatusClassOf(flow.status, flow.failed))) return false
    if (query !== "" && !lowerAscii(flow.host).includes(query)) return false
    return true
  })
}

export function toggleFilterValue<T>(values: readonly T[], value: T): T[] {
  return values.includes(value) ? values.filter((entry) => entry !== value) : [...values, value]
}

function trimZero(value: string): string {
  return value.endsWith(".0") ? value.slice(0, -2) : value
}

export function formatFlowDuration(ms: number | null): string {
  if (ms === null || !Number.isFinite(ms) || ms < 0) return "—"
  if (ms < 1) return "<1 ms"
  if (ms < 999.5) return `${Math.round(ms)} ms`
  const seconds = ms / 1000
  if (seconds < 9.95) return `${trimZero(seconds.toFixed(1))} s`
  if (seconds < 59.5) return `${Math.round(seconds)} s`
  const whole = Math.round(seconds)
  const minutes = Math.floor(whole / 60)
  const rest = whole % 60
  if (minutes < 60) return rest === 0 ? `${minutes} min` : `${minutes} min ${rest} s`
  const hours = Math.floor(minutes / 60)
  const restMinutes = minutes % 60
  return restMinutes === 0 ? `${hours} h` : `${hours} h ${restMinutes} min`
}

function pad(value: number): string {
  return value < 10 ? `0${value}` : String(value)
}

const dayMs = 86_400_000

export function formatFlowTime(epochMs: number, offsetMinutes = 0): string {
  if (!Number.isFinite(epochMs)) return "—"
  const offset = Number.isFinite(offsetMinutes) ? Math.trunc(offsetMinutes) : 0
  const shifted = Math.floor(epochMs) + offset * 60_000
  const inDay = ((shifted % dayMs) + dayMs) % dayMs
  const totalSeconds = Math.floor(inDay / 1000)
  const hours = Math.floor(totalSeconds / 3600)
  const minutes = Math.floor((totalSeconds % 3600) / 60)
  return `${pad(hours)}:${pad(minutes)}:${pad(totalSeconds % 60)}`
}

export function formatCaptureElapsed(ms: number): string {
  if (!Number.isFinite(ms) || ms < 0) return "0:00"
  const totalSeconds = Math.floor(ms / 1000)
  const hours = Math.floor(totalSeconds / 3600)
  const minutes = Math.floor((totalSeconds % 3600) / 60)
  const seconds = totalSeconds % 60
  return hours > 0 ? `${hours}:${pad(minutes)}:${pad(seconds)}` : `${minutes}:${pad(seconds)}`
}

export interface BodyPreview {
  kind: "empty" | "binary" | "text"
  text: string
  shown: number
  total: number
  truncated: boolean
}

const binarySample = 1024

function isBidiControl(code: number): boolean {
  return (
    code === 0x061c ||
    code === 0x200e ||
    code === 0x200f ||
    (code >= 0x202a && code <= 0x202e) ||
    (code >= 0x2066 && code <= 0x2069)
  )
}

function isHiddenControl(code: number): boolean {
  return (code < 0x20 && code !== 0x09 && code !== 0x0a && code !== 0x0d) || (code >= 0x7f && code <= 0x9f)
}

export function looksBinaryBody(text: string): boolean {
  const end = Math.min(text.length, binarySample)
  if (end === 0) return false
  let controls = 0
  for (let index = 0; index < end; index += 1) {
    const code = text.charCodeAt(index)
    if (code === 0) return true
    if (isHiddenControl(code) || code === 0xfffd) controls += 1
  }
  return controls / end > 0.1
}

export function sanitizeFlowText(text: string): string {
  let out = ""
  let start = 0
  for (let index = 0; index < text.length; index += 1) {
    const code = text.charCodeAt(index)
    if (!isBidiControl(code) && !isHiddenControl(code)) continue
    out += text.slice(start, index) + "�"
    start = index + 1
  }
  return start === 0 ? text : out + text.slice(start)
}

const binaryTypePrefixes = ["image/", "audio/", "video/", "font/"]
const binaryTypes = new Set([
  "application/octet-stream",
  "application/zip",
  "application/gzip",
  "application/pdf",
  "application/wasm",
  "application/x-protobuf",
  "application/protobuf",
  "application/grpc",
])
const maxContentTypeLength = 256

export function isBinaryContentType(contentType: string | null | undefined): boolean {
  if (!contentType || contentType.length > maxContentTypeLength) return false
  const semicolon = contentType.indexOf(";")
  const essence = lowerAscii((semicolon === -1 ? contentType : contentType.slice(0, semicolon)).trim())
  if (essence.endsWith("+json") || essence.endsWith("+xml") || essence === "image/svg+xml") return false
  return binaryTypes.has(essence) || binaryTypePrefixes.some((prefix) => essence.startsWith(prefix))
}

export function previewFlowBody(text: string | null | undefined, maxChars: number, binary = false): BodyPreview {
  const source = text ?? ""
  const total = source.length
  if (binary) return { kind: "binary", text: "", shown: 0, total, truncated: false }
  if (total === 0) return { kind: "empty", text: "", shown: 0, total: 0, truncated: false }
  if (looksBinaryBody(source)) return { kind: "binary", text: "", shown: 0, total, truncated: false }
  const cap = Math.max(0, Math.floor(Number.isFinite(maxChars) ? maxChars : 0))
  let shown = Math.min(total, cap)
  if (shown > 0 && shown < total) {
    const last = source.charCodeAt(shown - 1)
    if (last >= 0xd800 && last <= 0xdbff) shown -= 1
  }
  return { kind: "text", text: sanitizeFlowText(source.slice(0, shown)), shown, total, truncated: shown < total }
}
