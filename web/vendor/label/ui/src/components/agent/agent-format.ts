function whole(value: number, fallback: number): number {
  if (Number.isNaN(value)) return fallback
  if (value === Number.POSITIVE_INFINITY) return Number.MAX_SAFE_INTEGER
  return Math.max(0, Math.floor(value))
}

export interface ShortenedText {
  text: string
  clipped: boolean
}

export function shortenText(text: string, max: number): ShortenedText {
  const limit = whole(max, 0)
  if (text.length <= limit) return { text, clipped: false }
  let end = limit
  const code = text.charCodeAt(end - 1)
  if (end > 0 && code >= 0xd800 && code <= 0xdbff) end -= 1
  return { text: text.slice(0, end), clipped: true }
}

export interface TextSpan {
  text: string
  strong: boolean
  at: number
}

export function strongSpans(text: string, maxSpans = 200): TextSpan[] {
  const spans: TextSpan[] = []
  let at = 0
  while (at < text.length && spans.length < maxSpans) {
    const open = text.indexOf("**", at)
    const close = open === -1 ? -1 : text.indexOf("**", open + 2)
    if (open === -1 || close === -1 || close === open + 2) break
    if (open > at) spans.push({ text: text.slice(at, open), strong: false, at })
    spans.push({ text: text.slice(open + 2, close), strong: true, at: open })
    at = close + 2
  }
  if (at < text.length) spans.push({ text: text.slice(at), strong: false, at })
  return spans
}

export function isAtBottom(scrollTop: number, scrollHeight: number, clientHeight: number, threshold = 24): boolean {
  const gap = scrollHeight - scrollTop - clientHeight
  if (!Number.isFinite(gap)) return true
  return gap <= Math.max(0, threshold)
}

export function countdownLabel(ms: number): string {
  if (!Number.isFinite(ms) || ms <= 0) return "0:00"
  const total = Math.min(Math.ceil(ms / 1000), 99 * 3600 + 59 * 60 + 59)
  const hours = Math.floor(total / 3600)
  const minutes = Math.floor((total % 3600) / 60)
  const seconds = String(total % 60).padStart(2, "0")
  if (hours > 0) return `${hours}:${String(minutes).padStart(2, "0")}:${seconds}`
  return `${minutes}:${seconds}`
}

const maxCodeLength = 32

export function groupUserCode(code: string, size = 4): string[] {
  const step = Math.max(1, whole(size, 4))
  let clean = ""
  for (const char of code) {
    if (clean.length >= maxCodeLength) break
    const point = char.codePointAt(0) ?? 0
    const digit = point >= 48 && point <= 57
    const upper = point >= 65 && point <= 90
    const lower = point >= 97 && point <= 122
    if (digit || upper) clean += char
    else if (lower) clean += char.toUpperCase()
  }
  const groups: string[] = []
  for (let index = 0; index < clean.length; index += step) groups.push(clean.slice(index, index + step))
  return groups
}

const maxUrlLength = 2048

export function safeHttpUrl(url: string): string | null {
  const trimmed = url.trim()
  if (trimmed.length === 0 || trimmed.length > maxUrlLength) return null
  for (let index = 0; index < trimmed.length; index += 1) {
    const code = trimmed.charCodeAt(index)
    if (code <= 0x20 || code === 0x7f || (code >= 0x80 && code <= 0x9f)) return null
    if ((code >= 0x200b && code <= 0x200f) || (code >= 0x202a && code <= 0x202e) || (code >= 0x2066 && code <= 0x2069))
      return null
  }
  const lower = trimmed.slice(0, 8).toLowerCase()
  const rest = lower.startsWith("https://") ? trimmed.slice(8) : lower.startsWith("http://") ? trimmed.slice(7) : null
  if (rest === null) return null
  const host = rest.split(/[/?#]/, 1)[0] ?? ""
  if (host.length === 0 || host.includes("@") || host.includes("\\")) return null
  return trimmed
}

export interface ToolJsonLimits {
  maxChars?: number
  maxDepth?: number
  maxItems?: number
  maxString?: number
  maxParse?: number
}

export interface ToolJson {
  text: string
  truncated: boolean
}

class Budget {
  parts: string[] = []
  length = 0
  full = false
  max: number

  constructor(max: number) {
    this.max = max
  }

  push(chunk: string) {
    if (this.full) return
    const room = this.max - this.length
    if (chunk.length > room) {
      this.parts.push(chunk.slice(0, Math.max(0, room)))
      this.length = this.max
      this.full = true
      return
    }
    this.parts.push(chunk)
    this.length += chunk.length
  }
}

interface WalkLimits {
  maxDepth: number
  maxItems: number
  maxString: number
}

function quote(text: string, maxString: number): string {
  const { text: shown, clipped } = shortenText(text, maxString)
  return JSON.stringify(clipped ? `${shown}…` : shown)
}

function skipped(value: unknown): boolean {
  return value === undefined || typeof value === "function" || typeof value === "symbol"
}

function scalar(value: unknown, limits: WalkLimits): string {
  if (typeof value === "string") return quote(value, limits.maxString)
  if (typeof value === "number") return Number.isFinite(value) ? String(value) : "null"
  if (typeof value === "boolean") return value ? "true" : "false"
  if (typeof value === "bigint") return value.toString()
  return "null"
}

function moreLine(count: number): string {
  return `"… ${count} more"`
}

const unreadable = '"[Unreadable]"'

function readKey(value: object, key: PropertyKey): unknown {
  try {
    return (value as Record<PropertyKey, unknown>)[key]
  } catch {
    return "[Unreadable]"
  }
}

function ownKeys(value: object): string[] | null {
  try {
    return Object.keys(value)
  } catch {
    return null
  }
}

function arrayLength(value: object): number | null {
  try {
    return Array.isArray(value) ? value.length : null
  } catch {
    return null
  }
}

function walk(value: unknown, depth: number, out: Budget, seen: Set<object>, limits: WalkLimits) {
  if (out.full) return
  if (typeof value !== "object" || value === null) {
    out.push(scalar(value, limits))
    return
  }
  if (seen.has(value)) {
    out.push('"[Circular]"')
    return
  }
  const pad = "  ".repeat(depth + 1)
  const close = "  ".repeat(depth)
  const length = arrayLength(value)
  if (length !== null) {
    if (length === 0 || depth >= limits.maxDepth) {
      out.push(length === 0 ? "[]" : '"[…]"')
      return
    }
    seen.add(value)
    out.push("[\n")
    const count = Math.min(length, limits.maxItems)
    for (let index = 0; index < count && !out.full; index += 1) {
      out.push(pad)
      walk(readKey(value, index), depth + 1, out, seen, limits)
      out.push(index < count - 1 || length > count ? ",\n" : "\n")
    }
    if (length > count) out.push(`${pad}${moreLine(length - count)}\n`)
    out.push(`${close}]`)
    seen.delete(value)
    return
  }
  const keys = ownKeys(value)
  if (keys === null) {
    out.push(unreadable)
    return
  }
  const entries: [string, unknown][] = []
  let total = 0
  for (const key of keys) {
    const item = readKey(value, key)
    if (skipped(item)) continue
    total += 1
    if (entries.length < limits.maxItems) entries.push([key, item])
  }
  if (total === 0 || depth >= limits.maxDepth) {
    out.push(total === 0 ? "{}" : '"{…}"')
    return
  }
  seen.add(value)
  out.push("{\n")
  entries.forEach(([key, item], index) => {
    if (out.full) return
    out.push(`${pad}${quote(key, limits.maxString)}: `)
    walk(item, depth + 1, out, seen, limits)
    out.push(index < entries.length - 1 || total > entries.length ? ",\n" : "\n")
  })
  if (total > entries.length) out.push(`${pad}${moreLine(total - entries.length)}\n`)
  out.push(`${close}}`)
  seen.delete(value)
}

function looksLikeJson(text: string): boolean {
  const first = text.trimStart()[0]
  return first === "{" || first === "["
}

const unparsed = Symbol("unparsed")

function parseJson(text: string): unknown {
  try {
    return JSON.parse(text) as unknown
  } catch {
    return unparsed
  }
}

export function toolJson(value: unknown, limits: ToolJsonLimits = {}): ToolJson {
  const maxChars = whole(limits.maxChars ?? 8000, 8000)
  const walkLimits: WalkLimits = {
    maxDepth: whole(limits.maxDepth ?? 8, 8),
    maxItems: Math.max(1, whole(limits.maxItems ?? 50, 50)),
    maxString: whole(limits.maxString ?? 2000, 2000),
  }
  const maxParse = whole(limits.maxParse ?? 200_000, 200_000)
  if (value === undefined) return { text: "", truncated: false }
  if (typeof value === "string") {
    const parsed = value.length <= maxParse && looksLikeJson(value) ? parseJson(value) : unparsed
    if (parsed !== unparsed) return toolJson(parsed, { ...limits, maxParse: 0 })
    const { text, clipped } = shortenText(value, maxChars)
    return { text: clipped ? `${text}…` : text, truncated: clipped }
  }
  const out = new Budget(maxChars)
  walk(value, 0, out, new Set(), walkLimits)
  const text = out.parts.join("")
  return out.full ? { text: `${text}…`, truncated: true } : { text, truncated: false }
}
