export const maxIdLength = 128
export const maxLabelLength = 160
export const maxTextLength = 2000
export const maxUrlLength = 65_536
export const maxNumber = 1e15
export const maxErrors = 64

export type WidgetErrorCode =
  | "not_object"
  | "version"
  | "required"
  | "type"
  | "enum"
  | "range"
  | "too_long"
  | "too_many"
  | "too_deep"
  | "too_many_blocks"
  | "unknown_type"
  | "dropped"
  | "duplicate"
  | "reserved"
  | "url"
  | "invalid"
  | "internal"

export interface WidgetParseError {
  path: string
  code: WidgetErrorCode
}

export type WidgetParseResult<T> =
  | { ok: true; value: T; errors: WidgetParseError[] }
  | { ok: false; errors: WidgetParseError[] }

export type Dict = Readonly<Record<string, unknown>>

export const widgetImagePathPrefix = "/media/"

export interface WidgetParseOptions {
  imagePathPrefix?: string
}

export class Ctx {
  errors: WidgetParseError[] = []
  blocks = 0
  imagePathPrefix: string
  constructor(options: WidgetParseOptions = {}) {
    this.imagePathPrefix = options.imagePathPrefix ?? widgetImagePathPrefix
  }
  add(path: string, code: WidgetErrorCode) {
    if (this.errors.length < maxErrors) this.errors.push({ path, code })
  }
}

export const reservedNames = new Set(["__proto__", "constructor", "prototype"])

export function at(path: string, key: string | number): string {
  return path === "" ? String(key) : `${path}.${key}`
}

export function isDict(value: unknown): value is Dict {
  return typeof value === "object" && value !== null && !Array.isArray(value)
}

export function get(obj: Dict, key: string): unknown {
  return Object.hasOwn(obj, key) ? obj[key] : undefined
}

export function isUnsafe(code: number): boolean {
  return (
    code < 0x20 ||
    (code >= 0x7f && code < 0xa0) ||
    (code >= 0x202a && code <= 0x202e) ||
    (code >= 0x2066 && code <= 0x2069) ||
    (code >= 0xd800 && code <= 0xdfff) ||
    code === 0x200e ||
    code === 0x200f ||
    code === 0x061c ||
    code === 0x2028 ||
    code === 0x2029 ||
    code === 0xfeff
  )
}

export function clean(raw: string, cap: number): { text: string; cut: boolean } {
  let text = ""
  let kept = 0
  let scanned = 0
  for (const char of raw) {
    scanned += 1
    if (scanned > cap * 4) return { text, cut: true }
    if (isUnsafe(char.codePointAt(0) ?? 0)) continue
    if (kept + 1 > cap) return { text, cut: true }
    kept += 1
    text += char
  }
  return { text, cut: false }
}

export interface StrOpts {
  cap?: number
  required?: boolean
}

export function str(ctx: Ctx, obj: Dict, key: string, path: string, opts: StrOpts = {}): string | undefined {
  const { cap = maxLabelLength, required = false } = opts
  const raw = get(obj, key)
  const where = at(path, key)
  if (raw === undefined || raw === null) {
    if (required) ctx.add(where, "required")
    return undefined
  }
  if (typeof raw !== "string") {
    ctx.add(where, "type")
    return undefined
  }
  const { text, cut } = clean(raw, cap)
  if (cut) ctx.add(where, "too_long")
  const trimmed = text.trim()
  if (trimmed === "") {
    if (required) ctx.add(where, "required")
    return undefined
  }
  return text
}

export function isWidgetId(raw: string): boolean {
  if (raw.length === 0 || raw.length > maxIdLength) return false
  for (let index = 0; index < raw.length; index += 1) {
    const code = raw.charCodeAt(index)
    if (code < 0x21 || code > 0x7e) return false
  }
  return true
}

export function id(ctx: Ctx, obj: Dict, key: string, path: string): string | undefined {
  const raw = get(obj, key)
  const where = at(path, key)
  if (raw === undefined || raw === null) {
    ctx.add(where, "required")
    return undefined
  }
  if (typeof raw !== "string") {
    ctx.add(where, "type")
    return undefined
  }
  if (raw.length === 0 || raw.length > maxIdLength) {
    ctx.add(where, raw.length === 0 ? "required" : "too_long")
    return undefined
  }
  if (!isWidgetId(raw)) {
    ctx.add(where, "invalid")
    return undefined
  }
  return raw
}

export interface NumOpts {
  required?: boolean
  min?: number
  max?: number
  integer?: boolean
}

export function num(ctx: Ctx, obj: Dict, key: string, path: string, opts: NumOpts = {}): number | undefined {
  const { required = false, min = -maxNumber, max = maxNumber, integer = false } = opts
  const raw = get(obj, key)
  const where = at(path, key)
  if (raw === undefined || raw === null) {
    if (required) ctx.add(where, "required")
    return undefined
  }
  if (typeof raw !== "number") {
    ctx.add(where, "type")
    return undefined
  }
  if (!Number.isFinite(raw) || raw < min || raw > max || (integer && !Number.isInteger(raw))) {
    ctx.add(where, "range")
    return undefined
  }
  return raw
}

export function bool(ctx: Ctx, obj: Dict, key: string, path: string): boolean | undefined {
  const raw = get(obj, key)
  if (raw === undefined || raw === null) return undefined
  if (typeof raw !== "boolean") {
    ctx.add(at(path, key), "type")
    return undefined
  }
  return raw
}

export function oneOf<const T extends string>(
  ctx: Ctx,
  obj: Dict,
  key: string,
  path: string,
  list: readonly T[],
  required = false,
): T | undefined {
  const raw = get(obj, key)
  const where = at(path, key)
  if (raw === undefined || raw === null) {
    if (required) ctx.add(where, "required")
    return undefined
  }
  if (typeof raw !== "string") {
    ctx.add(where, "type")
    return undefined
  }
  const found = list.find((item) => item === raw)
  if (found === undefined) ctx.add(where, "enum")
  return found
}

export function array(
  ctx: Ctx,
  obj: Dict,
  key: string,
  path: string,
  cap: number,
  required = false,
): unknown[] | undefined {
  const raw = get(obj, key)
  const where = at(path, key)
  if (raw === undefined || raw === null) {
    if (required) ctx.add(where, "required")
    return undefined
  }
  if (!Array.isArray(raw)) {
    ctx.add(where, "type")
    return undefined
  }
  if (raw.length > cap) ctx.add(where, "too_many")
  return raw.slice(0, cap)
}

export function child(ctx: Ctx, obj: Dict, key: string, path: string, required = false): Dict | undefined {
  const raw = get(obj, key)
  const where = at(path, key)
  if (raw === undefined || raw === null) {
    if (required) ctx.add(where, "required")
    return undefined
  }
  if (!isDict(raw)) {
    ctx.add(where, "type")
    return undefined
  }
  return raw
}

export function startsWithFolded(value: string, prefix: string): boolean {
  if (value.length < prefix.length) return false
  return value.slice(0, prefix.length).toLowerCase() === prefix
}

const dataImagePrefixes = ["png", "jpeg", "webp", "gif"].flatMap((kind) => [
  `data:image/${kind};base64,`,
  `data:image/${kind},`,
])

export function safePath(raw: string, prefix: string): string | undefined {
  if (!prefix.startsWith("/") || prefix.startsWith("//") || !prefix.endsWith("/")) return undefined
  if (!raw.startsWith(prefix) || raw.length === prefix.length) return undefined
  const lower = raw.toLowerCase()
  if (lower.includes("%2e") || lower.includes("%2f") || lower.includes("%5c")) return undefined
  const path = raw.split(/[?#]/, 1)[0] ?? ""
  if (path.split("/").some((segment) => segment === "." || segment === "..")) return undefined
  return raw
}

export function safeImageUrl(raw: string, pathPrefix: string = widgetImagePathPrefix): string | undefined {
  if (raw.length === 0 || raw.length > maxUrlLength) return undefined
  for (let index = 0; index < raw.length; index += 1) {
    const code = raw.charCodeAt(index)
    if (code <= 0x20 || isUnsafe(code) || code === 0x5c) return undefined
  }
  if (raw.startsWith("/")) return safePath(raw, pathPrefix)
  if (dataImagePrefixes.some((prefix) => startsWithFolded(raw, prefix))) return raw
  if (!startsWithFolded(raw, "https://")) return undefined
  let parsed: URL
  try {
    parsed = new URL(raw)
  } catch {
    return undefined
  }
  if (parsed.protocol !== "https:" || parsed.hostname === "" || parsed.username || parsed.password) return undefined
  return raw
}

export function url(ctx: Ctx, obj: Dict, key: string, path: string, required = false): string | undefined {
  const raw = get(obj, key)
  const where = at(path, key)
  if (raw === undefined || raw === null) {
    if (required) ctx.add(where, "required")
    return undefined
  }
  if (typeof raw !== "string") {
    ctx.add(where, "type")
    return undefined
  }
  if (raw.length > maxUrlLength) {
    ctx.add(where, "too_long")
    return undefined
  }
  const safe = safeImageUrl(raw, ctx.imagePathPrefix)
  if (safe === undefined) ctx.add(where, "url")
  return safe
}

export function put<T extends object, K extends keyof T>(target: T, key: K, value: T[K] | undefined) {
  if (value !== undefined) target[key] = value
}

export function each<T>(
  ctx: Ctx,
  items: readonly unknown[],
  path: string,
  parse: (raw: Dict, path: string) => T | undefined,
  key?: (item: T) => string,
): T[] {
  const out: T[] = []
  const seen = new Set<string>()
  items.forEach((raw, index) => {
    const where = at(path, index)
    if (!isDict(raw)) {
      ctx.add(where, "type")
      return
    }
    const item = parse(raw, where)
    if (item === undefined) {
      ctx.add(where, "dropped")
      return
    }
    if (key) {
      const k = key(item)
      if (seen.has(k)) {
        ctx.add(where, "duplicate")
        return
      }
      seen.add(k)
    }
    out.push(item)
  })
  return out
}

export function numbers(
  ctx: Ctx,
  obj: Dict,
  key: string,
  path: string,
  cap: number,
  min: number,
  max: number,
  integer = false,
) {
  const items = array(ctx, obj, key, path, cap, true)
  if (!items) return undefined
  const out: number[] = []
  let bad = false
  for (const value of items) {
    if (
      typeof value === "number" &&
      Number.isFinite(value) &&
      value >= min &&
      value <= max &&
      (!integer || Number.isInteger(value))
    )
      out.push(value)
    else bad = true
  }
  if (bad) ctx.add(at(path, key), "range")
  return out
}

export function strings(ctx: Ctx, obj: Dict, key: string, path: string, cap: number, itemCap: number) {
  const items = array(ctx, obj, key, path, cap)
  if (!items) return undefined
  const out: string[] = []
  items.forEach((value, index) => {
    if (typeof value !== "string") {
      ctx.add(at(at(path, key), index), "type")
      out.push("")
      return
    }
    const { text, cut } = clean(value, itemCap)
    if (cut) ctx.add(at(at(path, key), index), "too_long")
    out.push(text)
  })
  return out
}
