import { formatBytes } from "../data-display/files"

export type ColumnType = "integer" | "real" | "text" | "bool" | "time" | "json" | "blob"

export type TimeUnit = "s" | "ms"

export interface BlobValue {
  type: "blob"
  size: number
  mime?: string
  bytes?: Uint8Array | readonly number[]
}

export type CellValue = null | string | number | boolean | BlobValue

export interface DataColumn {
  name: string
  type: ColumnType
  declaredType?: string
  primaryKey?: boolean
  notNull?: boolean
  timeUnit?: TimeUnit
  width?: number
}

export type CellView =
  | { kind: "null" }
  | { kind: "text"; text: string; full: string; empty: boolean }
  | { kind: "number"; text: string }
  | { kind: "bool"; text: string }
  | { kind: "time"; text: string; raw: string; iso: string }
  | { kind: "json"; text: string; full: string }
  | { kind: "blob"; text: string; size: string; mime?: string }

export const cellLimits = {
  preview: 160,
  title: 2000,
  json: 200_000,
  text: 100_000,
  hexBytes: 4096,
} as const

export function columnTypeOf(declared: string | undefined | null): ColumnType {
  const type = (declared ?? "").slice(0, 64).toUpperCase()
  if (type.includes("JSON")) return "json"
  if (type.includes("BOOL")) return "bool"
  if (type.includes("INT")) return "integer"
  if (type.includes("CHAR") || type.includes("CLOB") || type.includes("TEXT")) return "text"
  if (type === "" || type.includes("BLOB")) return "blob"
  if (type.includes("REAL") || type.includes("FLOA") || type.includes("DOUB")) return "real"
  if (type.includes("DATE") || type.includes("TIME")) return "time"
  return "real"
}

export function isBlob(value: CellValue): value is BlobValue {
  return typeof value === "object" && value !== null && value.type === "blob"
}

function isBidiControl(code: number): boolean {
  return (
    code === 0x061c ||
    (code >= 0x200e && code <= 0x200f) ||
    (code >= 0x202a && code <= 0x202e) ||
    (code >= 0x2066 && code <= 0x2069)
  )
}

function isControl(code: number): boolean {
  return (code < 0x20 && code !== 0x09 && code !== 0x0a && code !== 0x0d) || (code >= 0x7f && code <= 0x9f)
}

export function previewCellText(text: string, max: number = cellLimits.preview): string {
  const limit = Math.max(0, Math.floor(Number.isFinite(max) ? max : 0))
  let out = ""
  let count = 0
  let lastSpace = false
  let index = 0
  for (; index < text.length && count < limit; index += 1) {
    const code = text.charCodeAt(index)
    let next: string
    if (code === 0x0a || code === 0x0d || code === 0x09 || code === 0x20) {
      if (lastSpace) continue
      next = " "
    } else if (isControl(code) || isBidiControl(code)) {
      next = "�"
    } else {
      next = text[index] ?? ""
    }
    lastSpace = next === " "
    out += next
    count += 1
  }
  return index < text.length ? `${out}…` : out
}

export function capText(text: string, max: number): { text: string; hidden: number } {
  const limit = Math.max(0, Math.floor(Number.isFinite(max) ? max : 0))
  if (text.length <= limit) return { text, hidden: 0 }
  return { text: text.slice(0, limit), hidden: text.length - limit }
}

export function stripBidi(text: string): string {
  let out = ""
  for (let index = 0; index < text.length; index += 1) {
    const code = text.charCodeAt(index)
    out += isBidiControl(code) || isControl(code) ? "�" : (text[index] ?? "")
  }
  return out
}

export function compactJson(text: string, max: number = cellLimits.preview): string {
  const limit = Math.max(0, Math.floor(Number.isFinite(max) ? max : 0))
  let out = ""
  let inString = false
  let escaped = false
  for (let index = 0; index < text.length; index += 1) {
    if (out.length >= limit) return `${out}…`
    const char = text[index] ?? ""
    const code = text.charCodeAt(index)
    if (inString) {
      out += isControl(code) || isBidiControl(code) ? "�" : char
      if (escaped) escaped = false
      else if (char === "\\") escaped = true
      else if (char === '"') inString = false
      continue
    }
    if (char === " " || char === "\n" || char === "\r" || char === "\t") continue
    if (char === '"') inString = true
    out += isControl(code) || isBidiControl(code) ? "�" : char
  }
  return out
}

export interface PrettyJson {
  text: string
  valid: boolean
  truncated: boolean
}

export interface PrettyJsonLimits {
  maxChars?: number
  maxIndent?: number
}

function opensStructure(text: string): boolean {
  for (let index = 0; index < text.length; index += 1) {
    const char = text[index]
    if (char === " " || char === "\n" || char === "\r" || char === "\t") continue
    return char === "{" || char === "["
  }
  return false
}

function nextSignificant(text: string, from: number): string | undefined {
  for (let index = from; index < text.length; index += 1) {
    const char = text[index]
    if (char !== " " && char !== "\n" && char !== "\r" && char !== "\t") return char
  }
  return undefined
}

export function prettyJson(
  input: string,
  { maxChars = cellLimits.json, maxIndent = 32 }: PrettyJsonLimits = {},
): PrettyJson {
  const limit = Math.max(0, Math.floor(Number.isFinite(maxChars) ? maxChars : 0))
  const deepest = Math.max(0, Math.floor(Number.isFinite(maxIndent) ? maxIndent : 0))
  if (!opensStructure(input)) {
    const capped = capText(input, limit)
    return { text: capped.text, valid: false, truncated: capped.hidden > 0 }
  }
  const parts: string[] = []
  let length = 0
  let depth = 0
  let inString = false
  let escaped = false
  let balanced = true
  const push = (piece: string) => {
    parts.push(piece)
    length += piece.length
  }
  const indent = () => `\n${"  ".repeat(Math.min(depth, deepest))}`
  for (let index = 0; index < input.length; index += 1) {
    if (length >= limit) {
      const text = parts.join("").slice(0, limit)
      return { text, valid: false, truncated: true }
    }
    const char = input[index] ?? ""
    if (inString) {
      push(char)
      if (escaped) escaped = false
      else if (char === "\\") escaped = true
      else if (char === '"') inString = false
      continue
    }
    if (char === " " || char === "\n" || char === "\r" || char === "\t") continue
    if (char === '"') {
      inString = true
      push(char)
    } else if (char === "{" || char === "[") {
      const close = char === "{" ? "}" : "]"
      if (nextSignificant(input, index + 1) === close) {
        push(char + close)
        while (input[index + 1] !== close) index += 1
        index += 1
      } else {
        depth += 1
        push(char + indent())
      }
    } else if (char === "}" || char === "]") {
      depth -= 1
      if (depth < 0) {
        balanced = false
        depth = 0
      }
      push(indent() + char)
    } else if (char === ",") {
      push(`,${indent()}`)
    } else if (char === ":") {
      push(": ")
    } else {
      push(char)
    }
  }
  const valid = balanced && depth === 0 && !inString
  if (!valid) {
    const capped = capText(input, limit)
    return { text: capped.text, valid: false, truncated: capped.hidden > 0 }
  }
  return { text: parts.join(""), valid: true, truncated: false }
}

export interface HexRow {
  offset: string
  hex: string
  ascii: string
}

export interface HexDump {
  rows: HexRow[]
  shown: number
  hidden: number
}

function byteAt(bytes: Uint8Array | readonly number[], index: number): number {
  const value = bytes[index] ?? 0
  return Number.isFinite(value) ? Math.trunc(value) & 0xff : 0
}

export function hexDump(
  bytes: Uint8Array | readonly number[],
  { maxBytes = cellLimits.hexBytes, width = 16 }: { maxBytes?: number; width?: number } = {},
): HexDump {
  const cap = Math.max(0, Math.floor(Number.isFinite(maxBytes) ? maxBytes : 0))
  const step = Math.min(64, Math.max(1, Math.floor(Number.isFinite(width) ? width : 16)))
  const shown = Math.min(bytes.length, cap)
  const rows: HexRow[] = []
  for (let start = 0; start < shown; start += step) {
    const end = Math.min(shown, start + step)
    const hex: string[] = []
    let ascii = ""
    for (let index = start; index < end; index += 1) {
      const byte = byteAt(bytes, index)
      hex.push(byte.toString(16).padStart(2, "0"))
      ascii += byte > 0x20 && byte < 0x7f ? String.fromCharCode(byte) : "."
    }
    rows.push({ offset: start.toString(16).padStart(8, "0"), hex: hex.join(" "), ascii })
  }
  return { rows, shown, hidden: bytes.length - shown }
}

export function blobLabel(size: number): string {
  return `BLOB · ${formatBytes(size)}`
}

export type TimeFormatter = (value: number, unit?: TimeUnit) => { text: string; iso: string } | null

function pad(value: number, size = 2): string {
  return String(value).padStart(size, "0")
}

function isoUtc(date: Date): string {
  return `${pad(date.getUTCFullYear(), 4)}-${pad(date.getUTCMonth() + 1)}-${pad(date.getUTCDate())}T${pad(date.getUTCHours())}:${pad(date.getUTCMinutes())}:${pad(date.getUTCSeconds())}Z`
}

const maxEpochMs = 8.64e15

export function toEpochMs(value: number, unit: TimeUnit = "s"): number | null {
  if (!Number.isFinite(value)) return null
  const ms = unit === "s" ? value * 1000 : value
  if (Math.abs(ms) > maxEpochMs) return null
  return ms
}

export function makeTimeFormatter(timeZone: string): TimeFormatter {
  let format: Intl.DateTimeFormat
  try {
    format = new Intl.DateTimeFormat("en-US", {
      timeZone,
      hourCycle: "h23",
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
      second: "2-digit",
    })
  } catch {
    format = new Intl.DateTimeFormat("en-US", {
      timeZone: "UTC",
      hourCycle: "h23",
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
      second: "2-digit",
    })
  }
  return (value, unit = "s") => {
    const ms = toEpochMs(value, unit)
    if (ms === null) return null
    const date = new Date(ms)
    const parts: Record<string, string> = {}
    for (const part of format.formatToParts(date)) parts[part.type] = part.value
    const text = `${parts.year ?? ""}-${parts.month ?? ""}-${parts.day ?? ""} ${parts.hour ?? ""}:${parts.minute ?? ""}:${parts.second ?? ""}`
    return { text, iso: isoUtc(date) }
  }
}

function numberText(value: number): string {
  if (Number.isNaN(value)) return "NaN"
  if (!Number.isFinite(value)) return value > 0 ? "Infinity" : "-Infinity"
  return String(value)
}

export function viewCell(
  value: CellValue,
  column: Pick<DataColumn, "type" | "timeUnit">,
  formatTime: TimeFormatter,
): CellView {
  if (value === null || value === undefined) return { kind: "null" }
  if (isBlob(value)) {
    const size = formatBytes(value.size)
    return { kind: "blob", text: blobLabel(value.size), size, mime: value.mime }
  }
  if (typeof value === "boolean") return { kind: "bool", text: value ? "true" : "false" }
  if (typeof value === "number") {
    if (column.type === "time") {
      const time = formatTime(value, column.timeUnit)
      if (time) return { kind: "time", text: time.text, raw: numberText(value), iso: time.iso }
    }
    if (column.type === "bool" && (value === 0 || value === 1))
      return { kind: "bool", text: value === 1 ? "true" : "false" }
    return { kind: "number", text: numberText(value) }
  }
  if (typeof value !== "string") return { kind: "null" }
  if (column.type === "json")
    return { kind: "json", text: compactJson(value), full: capText(value, cellLimits.title).text }
  if (column.type === "integer" || column.type === "real") return { kind: "number", text: previewCellText(value, 40) }
  return {
    kind: "text",
    text: previewCellText(value),
    full: capText(value, cellLimits.title).text,
    empty: value.length === 0,
  }
}

export function isEndAligned(view: CellView): boolean {
  return view.kind === "number"
}

export const defaultColumnWidth: Record<ColumnType, number> = {
  integer: 96,
  real: 104,
  bool: 72,
  time: 168,
  text: 200,
  json: 220,
  blob: 140,
}

export function columnWidth(column: Pick<DataColumn, "type" | "width">): number {
  const width = column.width
  if (width === undefined || !Number.isFinite(width)) return defaultColumnWidth[column.type]
  return Math.min(800, Math.max(48, Math.round(width)))
}

export function plural(count: number, one: string, many: string): string {
  return count === 1 ? one : many
}

export function resultSummary(result: { rowCount: number; durationMs: number; truncated?: boolean }): string {
  const rows = Number.isFinite(result.rowCount) ? Math.max(0, Math.trunc(result.rowCount)) : 0
  const ms = Number.isFinite(result.durationMs) ? Math.max(0, Math.round(result.durationMs)) : 0
  const count = new Intl.NumberFormat("en-US").format(rows)
  return `${count} ${plural(rows, "row", "rows")} in ${ms} ms${result.truncated ? " (truncated)" : ""}`
}

export function visibleFiles<T>(files: readonly T[], max = 3): { shown: readonly T[]; hidden: number } {
  const limit = Math.max(1, Math.floor(Number.isFinite(max) ? max : 3))
  if (files.length <= limit) return { shown: files, hidden: 0 }
  return { shown: files.slice(0, limit - 1), hidden: files.length - (limit - 1) }
}

export type JsonTokenKind = "key" | "string" | "number" | "literal" | "plain"

export interface JsonToken {
  kind: JsonTokenKind
  text: string
  start: number
}

const literals = new Set(["true", "false", "null"])

function isDigit(char: string): boolean {
  return char >= "0" && char <= "9"
}

function isWordChar(char: string): boolean {
  return char >= "a" && char <= "z"
}

export function jsonTokens(text: string, maxTokens = 20_000): JsonToken[] {
  const tokens: JsonToken[] = []
  const cap = Math.max(1, Math.floor(Number.isFinite(maxTokens) ? maxTokens : 20_000))
  let plainStart = 0
  let index = 0
  const flushPlain = (end: number) => {
    if (end > plainStart) tokens.push({ kind: "plain", text: text.slice(plainStart, end), start: plainStart })
  }
  while (index < text.length) {
    if (tokens.length >= cap - 1) break
    const char = text.charAt(index)
    let end = index
    let kind: JsonTokenKind | null = null
    if (char === '"') {
      end = index + 1
      while (end < text.length && text.charAt(end) !== '"') end += text.charAt(end) === "\\" ? 2 : 1
      end = Math.min(text.length, end + 1)
      let next = end
      while (next < text.length && (text.charAt(next) === " " || text.charAt(next) === "\t")) next += 1
      kind = text.charAt(next) === ":" ? "key" : "string"
    } else if (isDigit(char) || (char === "-" && isDigit(text.charAt(index + 1)))) {
      end = index + 1
      while (end < text.length && /[0-9.eE+-]/.test(text.charAt(end))) end += 1
      kind = "number"
    } else if (isWordChar(char) && (index === 0 || !isWordChar(text.charAt(index - 1)))) {
      end = index
      while (end < text.length && isWordChar(text.charAt(end))) end += 1
      kind = literals.has(text.slice(index, end)) ? "literal" : null
    }
    if (kind) {
      flushPlain(index)
      tokens.push({ kind, text: text.slice(index, end), start: index })
      plainStart = end
      index = end
    } else {
      index = Math.max(index + 1, end)
    }
  }
  if (plainStart < text.length) tokens.push({ kind: "plain", text: text.slice(plainStart), start: plainStart })
  return tokens
}
