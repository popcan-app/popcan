import { maxActionFields, maxSelectOptions } from "./action-form-values"
import { maxStackedBars, maxStackedSeries } from "./chart-path"
import { maxBarWidth, maxBars, maxMatrixSize } from "./code-matrix"
import {
  actionFieldKinds,
  meterTones,
  walletColors,
  walletTones,
  widgetAccents,
  widgetBlockTypes,
  widgetButtonVariants,
  widgetChartKinds,
  widgetChartTones,
  widgetIcons,
  widgetProgressVariants,
  widgetSchemaVersion,
  widgetSizes,
  widgetStatVariants,
  widgetStatuses,
  widgetTones,
  type WalletPass,
  type WalletPassBody,
  type WidgetBlock,
  type WidgetStatBlock,
  type WidgetProgressBlock,
  type WidgetTierBlock,
  type WidgetListBlock,
  type WidgetChartSeriesDef,
  type WidgetStackedChartBlock,
  type WidgetValueChartBlock,
  type WidgetButtonBlock,
  type WidgetUpdatedBlock,
  type WidgetCaptionBlock,
  type WidgetCtaBlock,
  type WidgetCodeDef,
  type WidgetDefinition,
  type WidgetFieldDef,
  type WidgetFieldOptionDef,
  type WidgetListItemDef,
  type WidgetMeterDef,
  type WidgetRingDef,
  type WidgetShortcutDef,
  type WidgetShotDef,
  type WidgetStampsDef,
} from "./schema"
import { maxStamps } from "./wallet-face"

export const maxIdLength = 128
export const maxLabelLength = 160
export const maxTextLength = 2000
export const maxUrlLength = 65_536
export const maxBlocks = 64
export const maxRowDepth = 3
export const maxListItems = 50
export const maxChartPoints = 512
export const maxChartLabelCount = 24
export const maxChartBars = maxStackedBars
export const maxChartSeries = maxStackedSeries
export const maxQrSize = maxMatrixSize
export const maxBarcodeBars = maxBars
export const maxShortcuts = 8
export const maxGalleryItems = 24
export const maxFields = maxActionFields
export const maxFieldOptions = maxSelectOptions
export const maxFieldNameLength = 64
export const maxPassStamps = maxStamps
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

type Dict = Readonly<Record<string, unknown>>

export const widgetImagePathPrefix = "/media/"

export interface WidgetParseOptions {
  imagePathPrefix?: string
}

class Ctx {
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

const reservedNames = new Set(["__proto__", "constructor", "prototype"])

function at(path: string, key: string | number): string {
  return path === "" ? String(key) : `${path}.${key}`
}

function isDict(value: unknown): value is Dict {
  return typeof value === "object" && value !== null && !Array.isArray(value)
}

function get(obj: Dict, key: string): unknown {
  return Object.hasOwn(obj, key) ? obj[key] : undefined
}

function isUnsafe(code: number): boolean {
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

function clean(raw: string, cap: number): { text: string; cut: boolean } {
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

interface StrOpts {
  cap?: number
  required?: boolean
}

function str(ctx: Ctx, obj: Dict, key: string, path: string, opts: StrOpts = {}): string | undefined {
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

function id(ctx: Ctx, obj: Dict, key: string, path: string): string | undefined {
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

interface NumOpts {
  required?: boolean
  min?: number
  max?: number
  integer?: boolean
}

function num(ctx: Ctx, obj: Dict, key: string, path: string, opts: NumOpts = {}): number | undefined {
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

function bool(ctx: Ctx, obj: Dict, key: string, path: string): boolean | undefined {
  const raw = get(obj, key)
  if (raw === undefined || raw === null) return undefined
  if (typeof raw !== "boolean") {
    ctx.add(at(path, key), "type")
    return undefined
  }
  return raw
}

function oneOf<const T extends string>(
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

function array(ctx: Ctx, obj: Dict, key: string, path: string, cap: number, required = false): unknown[] | undefined {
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

function child(ctx: Ctx, obj: Dict, key: string, path: string, required = false): Dict | undefined {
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

function startsWithFolded(value: string, prefix: string): boolean {
  if (value.length < prefix.length) return false
  return value.slice(0, prefix.length).toLowerCase() === prefix
}

const dataImagePrefixes = ["png", "jpeg", "webp", "gif"].flatMap((kind) => [
  `data:image/${kind};base64,`,
  `data:image/${kind},`,
])

function safePath(raw: string, prefix: string): string | undefined {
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

function url(ctx: Ctx, obj: Dict, key: string, path: string, required = false): string | undefined {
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

function put<T extends object, K extends keyof T>(target: T, key: K, value: T[K] | undefined) {
  if (value !== undefined) target[key] = value
}

function each<T>(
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

function numbers(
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

function strings(ctx: Ctx, obj: Dict, key: string, path: string, cap: number, itemCap: number) {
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

function ring(ctx: Ctx, obj: Dict, path: string): WidgetRingDef | undefined {
  const value = num(ctx, obj, "value", path, { required: true })
  const label = str(ctx, obj, "label", path, { required: true })
  if (value === undefined || label === undefined) return undefined
  const out: WidgetRingDef = { value, label }
  put(out, "max", num(ctx, obj, "max", path, { min: 0 }))
  return out
}

function fieldOption(ctx: Ctx, obj: Dict, path: string): WidgetFieldOptionDef | undefined {
  const value = str(ctx, obj, "value", path, { cap: maxLabelLength, required: true })
  const label = str(ctx, obj, "label", path, { required: true })
  return value === undefined || label === undefined ? undefined : { value, label }
}

function field(ctx: Ctx, obj: Dict, path: string): WidgetFieldDef | undefined {
  const kind = oneOf(ctx, obj, "kind", path, actionFieldKinds, true)
  const name = id(ctx, obj, "name", path)
  const label = str(ctx, obj, "label", path, { required: true })
  if (kind === undefined || name === undefined || label === undefined) return undefined
  if (name.length > maxFieldNameLength) {
    ctx.add(at(path, "name"), "too_long")
    return undefined
  }
  if (reservedNames.has(name)) {
    ctx.add(at(path, "name"), "reserved")
    return undefined
  }
  const out: WidgetFieldDef = { kind, name, label }
  put(out, "description", str(ctx, obj, "description", path, { cap: maxTextLength }))
  put(out, "required", bool(ctx, obj, "required", path))
  if (kind === "text") {
    put(out, "placeholder", str(ctx, obj, "placeholder", path))
    put(out, "maxLength", num(ctx, obj, "maxLength", path, { min: 1, max: maxTextLength }))
    put(out, "multiline", bool(ctx, obj, "multiline", path))
  }
  if (kind === "number") {
    put(out, "min", num(ctx, obj, "min", path))
    put(out, "max", num(ctx, obj, "max", path))
    put(out, "step", num(ctx, obj, "step", path, { min: 0 }))
    put(out, "unit", str(ctx, obj, "unit", path))
  }
  if (kind === "select") {
    const raw = array(ctx, obj, "options", path, maxFieldOptions, true)
    const options = raw
      ? each(
          ctx,
          raw,
          at(path, "options"),
          (item, where) => fieldOption(ctx, item, where),
          (o) => o.value,
        )
      : []
    if (options.length === 0) {
      ctx.add(at(path, "options"), "required")
      return undefined
    }
    out.options = options
  }
  return out
}

function fields(ctx: Ctx, obj: Dict, path: string): WidgetFieldDef[] | undefined {
  const raw = array(ctx, obj, "fields", path, maxFields)
  if (!raw) return undefined
  return each(
    ctx,
    raw,
    at(path, "fields"),
    (item, where) => field(ctx, item, where),
    (f) => f.name,
  )
}

function codeDef(ctx: Ctx, obj: Dict, path: string): WidgetCodeDef | undefined {
  const kind = oneOf(ctx, obj, "kind", path, ["qr", "barcode"] as const, true)
  const label = str(ctx, obj, "label", path, { required: true })
  if (kind === undefined || label === undefined) return undefined
  const caption = str(ctx, obj, "caption", path)
  if (kind === "barcode") {
    const bars = numbers(ctx, obj, "bars", path, maxBarcodeBars, 0, maxBarWidth, true)
    if (!bars) return undefined
    const out: WidgetCodeDef = { kind, bars, label }
    put(out, "caption", caption)
    return out
  }
  const rows = array(ctx, obj, "modules", path, maxQrSize, true)
  if (!rows) return undefined
  if (rows.length === 0) {
    ctx.add(at(path, "modules"), "required")
    return undefined
  }
  const modules: string[] = []
  for (const [index, row] of rows.entries()) {
    const where = at(at(path, "modules"), index)
    if (typeof row !== "string") {
      ctx.add(where, "type")
      return undefined
    }
    if (row.length > maxQrSize) {
      ctx.add(where, "too_long")
      return undefined
    }
    if (row.length === 0 || (modules[0] !== undefined && row.length !== modules[0].length)) {
      ctx.add(where, "invalid")
      return undefined
    }
    for (let x = 0; x < row.length; x += 1) {
      const char = row.charCodeAt(x)
      if (char !== 0x30 && char !== 0x31) {
        ctx.add(where, "invalid")
        return undefined
      }
    }
    modules.push(row)
  }
  const out: WidgetCodeDef = { kind, modules, label }
  put(out, "caption", caption)
  return out
}

function stamps(ctx: Ctx, obj: Dict, path: string): WidgetStampsDef | undefined {
  const have = num(ctx, obj, "have", path, { required: true, min: 0, max: maxPassStamps, integer: true })
  const of = num(ctx, obj, "of", path, { required: true, min: 0, max: maxPassStamps, integer: true })
  const label = str(ctx, obj, "label", path, { required: true })
  return have === undefined || of === undefined || label === undefined ? undefined : { have, of, label }
}

function meter(ctx: Ctx, obj: Dict, path: string): WidgetMeterDef | undefined {
  const value = num(ctx, obj, "value", path, { required: true })
  const label = str(ctx, obj, "label", path, { required: true })
  if (value === undefined || label === undefined) return undefined
  const out: WidgetMeterDef = { value, label }
  put(out, "max", num(ctx, obj, "max", path, { min: 0 }))
  put(out, "tone", oneOf(ctx, obj, "tone", path, meterTones))
  return out
}

function optionalChild<T>(
  ctx: Ctx,
  obj: Dict,
  key: string,
  path: string,
  parse: (raw: Dict, path: string) => T | undefined,
): T | undefined {
  const raw = child(ctx, obj, key, path)
  if (!raw) return undefined
  const value = parse(raw, at(path, key))
  if (value === undefined) ctx.add(at(path, key), "dropped")
  return value
}

function passBody(ctx: Ctx, obj: Dict, path: string): WalletPassBody | undefined {
  const passId = id(ctx, obj, "id", path)
  const name = str(ctx, obj, "name", path, { required: true })
  if (passId === undefined || name === undefined) return undefined
  const out: WalletPassBody = { id: passId, name }
  put(out, "subtitle", str(ctx, obj, "subtitle", path))
  put(out, "tone", oneOf(ctx, obj, "tone", path, walletTones))
  put(out, "color", oneOf(ctx, obj, "color", path, walletColors))
  put(out, "icon", oneOf(ctx, obj, "icon", path, widgetIcons))
  put(out, "number", str(ctx, obj, "number", path, { cap: 64 }))
  put(out, "revealNumber", bool(ctx, obj, "revealNumber", path))
  put(out, "balance", str(ctx, obj, "balance", path))
  put(out, "unit", str(ctx, obj, "unit", path))
  put(out, "note", str(ctx, obj, "note", path, { cap: maxTextLength }))
  put(
    out,
    "stamps",
    optionalChild(ctx, obj, "stamps", path, (raw, where) => stamps(ctx, raw, where)),
  )
  put(
    out,
    "meter",
    optionalChild(ctx, obj, "meter", path, (raw, where) => meter(ctx, raw, where)),
  )
  put(
    out,
    "code",
    optionalChild(ctx, obj, "code", path, (raw, where) => codeDef(ctx, raw, where)),
  )
  return out
}

function listItem(ctx: Ctx, obj: Dict, path: string): WidgetListItemDef | undefined {
  const itemId = id(ctx, obj, "id", path)
  const title = str(ctx, obj, "title", path, { required: true })
  if (itemId === undefined || title === undefined) return undefined
  const out: WidgetListItemDef = { id: itemId, title }
  put(out, "detail", str(ctx, obj, "detail", path))
  put(out, "value", str(ctx, obj, "value", path))
  put(out, "status", oneOf(ctx, obj, "status", path, widgetStatuses))
  put(out, "statusLabel", str(ctx, obj, "statusLabel", path))
  put(out, "image", url(ctx, obj, "image", path))
  return out
}

function chartSeries(ctx: Ctx, obj: Dict, path: string): WidgetChartSeriesDef | undefined {
  const itemId = id(ctx, obj, "id", path)
  const label = str(ctx, obj, "label", path, { required: true })
  const raw = array(ctx, obj, "values", path, maxChartBars, true)
  if (itemId === undefined || label === undefined || !raw) return undefined
  let bad = false
  const values = raw.map((value) => {
    if (typeof value === "number" && Number.isFinite(value) && value >= 0 && value <= maxNumber) return value
    bad = true
    return 0
  })
  if (bad) ctx.add(at(path, "values"), "range")
  const out: WidgetChartSeriesDef = { id: itemId, label, values }
  put(out, "tone", oneOf(ctx, obj, "tone", path, widgetChartTones))
  return out
}

function shortcut(ctx: Ctx, obj: Dict, path: string): WidgetShortcutDef | undefined {
  const itemId = id(ctx, obj, "id", path)
  const label = str(ctx, obj, "label", path, { required: true })
  const icon = oneOf(ctx, obj, "icon", path, widgetIcons, true)
  const action = id(ctx, obj, "action", path)
  if (itemId === undefined || label === undefined || icon === undefined || action === undefined) return undefined
  const out: WidgetShortcutDef = { id: itemId, label, icon, action }
  put(out, "accent", oneOf(ctx, obj, "accent", path, widgetAccents))
  put(out, "title", str(ctx, obj, "title", path))
  return out
}

function shot(ctx: Ctx, obj: Dict, path: string): WidgetShotDef | undefined {
  const itemId = id(ctx, obj, "id", path)
  const label = str(ctx, obj, "label", path, { required: true })
  if (itemId === undefined || label === undefined) return undefined
  const out: WidgetShotDef = { id: itemId, label }
  put(out, "src", url(ctx, obj, "src", path))
  put(out, "failed", bool(ctx, obj, "failed", path))
  if (get(obj, "action") !== undefined) put(out, "action", id(ctx, obj, "action", path))
  return out
}

function blockBody(ctx: Ctx, obj: Dict, path: string, depth: number): WidgetBlock | undefined {
  const type = get(obj, "type")
  if (type === undefined) {
    ctx.add(at(path, "type"), "required")
    return undefined
  }
  if (typeof type !== "string") {
    ctx.add(at(path, "type"), "type")
    return undefined
  }
  const known = widgetBlockTypes.find((item) => item === type)
  if (known === undefined) {
    ctx.add(at(path, "type"), "unknown_type")
    return undefined
  }
  switch (known) {
    case "text": {
      const text = str(ctx, obj, "text", path, { cap: maxTextLength, required: true })
      return text === undefined ? undefined : { type: known, text }
    }
    case "stat": {
      const value = str(ctx, obj, "value", path, { required: true })
      if (value === undefined) return undefined
      const out: WidgetStatBlock = { type: known, value }
      put(out, "unit", str(ctx, obj, "unit", path))
      put(out, "delta", str(ctx, obj, "delta", path))
      put(out, "caption", str(ctx, obj, "caption", path))
      put(out, "variant", oneOf(ctx, obj, "variant", path, widgetStatVariants))
      put(
        out,
        "ring",
        optionalChild(ctx, obj, "ring", path, (raw, where) => ring(ctx, raw, where)),
      )
      return out
    }
    case "progress": {
      const value = num(ctx, obj, "value", path, { required: true })
      const label = str(ctx, obj, "label", path, { required: true })
      if (value === undefined || label === undefined) return undefined
      const out: WidgetProgressBlock = { type: known, value, label }
      put(out, "max", num(ctx, obj, "max", path, { min: 0 }))
      put(out, "valueText", str(ctx, obj, "valueText", path))
      put(out, "suffix", str(ctx, obj, "suffix", path))
      put(out, "caption", str(ctx, obj, "caption", path))
      put(out, "variant", oneOf(ctx, obj, "variant", path, widgetProgressVariants))
      return out
    }
    case "tier": {
      const name = str(ctx, obj, "name", path, { required: true })
      const value = num(ctx, obj, "value", path, { required: true })
      const label = str(ctx, obj, "label", path, { required: true })
      if (name === undefined || value === undefined || label === undefined) return undefined
      const out: WidgetTierBlock = { type: known, name, value, label }
      put(out, "max", num(ctx, obj, "max", path, { min: 0 }))
      put(out, "next", str(ctx, obj, "next", path))
      return out
    }
    case "list": {
      const raw = array(ctx, obj, "items", path, maxListItems, true)
      if (!raw) return undefined
      const items = each(
        ctx,
        raw,
        at(path, "items"),
        (item, where) => listItem(ctx, item, where),
        (i) => i.id,
      )
      const out: WidgetListBlock = { type: known, items }
      put(out, "maxItems", num(ctx, obj, "maxItems", path, { min: 0, max: maxListItems, integer: true }))
      put(out, "empty", str(ctx, obj, "empty", path))
      put(out, "mono", bool(ctx, obj, "mono", path))
      return out
    }
    case "chart": {
      const kind = oneOf(ctx, obj, "kind", path, widgetChartKinds, true)
      const label = str(ctx, obj, "label", path, { required: true })
      if (kind === "stacked-bar") {
        const raw = array(ctx, obj, "series", path, maxChartSeries, true)
        if (label === undefined || !raw) return undefined
        const series = each(
          ctx,
          raw,
          at(path, "series"),
          (item, where) => chartSeries(ctx, item, where),
          (item) => item.id,
        )
        if (series.length === 0) {
          ctx.add(at(path, "series"), "required")
          return undefined
        }
        const out: WidgetStackedChartBlock = { type: known, kind, series, label }
        put(out, "labels", strings(ctx, obj, "labels", path, maxChartBars, 32))
        put(out, "empty", str(ctx, obj, "empty", path))
        put(out, "startLabel", str(ctx, obj, "startLabel", path))
        put(out, "endLabel", str(ctx, obj, "endLabel", path))
        return out
      }
      const values = numbers(ctx, obj, "values", path, maxChartPoints, -maxNumber, maxNumber)
      if (kind === undefined || label === undefined || values === undefined) return undefined
      const out: WidgetValueChartBlock = { type: known, kind, values, label }
      put(out, "labels", strings(ctx, obj, "labels", path, maxChartLabelCount, 32))
      put(out, "bleed", bool(ctx, obj, "bleed", path))
      put(out, "empty", str(ctx, obj, "empty", path))
      return out
    }
    case "code": {
      const def = codeDef(ctx, obj, path)
      return def === undefined ? undefined : { type: known, ...def }
    }
    case "image": {
      const src = url(ctx, obj, "src", path, true)
      const alt = get(obj, "alt") === "" ? "" : str(ctx, obj, "alt", path, { required: true })
      return src === undefined || alt === undefined ? undefined : { type: known, src, alt }
    }
    case "button": {
      const label = str(ctx, obj, "label", path, { required: true })
      const action = id(ctx, obj, "action", path)
      if (label === undefined || action === undefined) return undefined
      const out: WidgetButtonBlock = { type: known, label, action }
      put(out, "variant", oneOf(ctx, obj, "variant", path, widgetButtonVariants))
      put(out, "fields", fields(ctx, obj, path))
      return out
    }
    case "row": {
      if (depth >= maxRowDepth) {
        ctx.add(path, "too_deep")
        return undefined
      }
      const raw = array(ctx, obj, "blocks", path, maxBlocks, true)
      if (!raw) return undefined
      return { type: known, blocks: blocks(ctx, raw, at(path, "blocks"), depth + 1) }
    }
    case "divider":
      return { type: known }
    case "updated": {
      const out: WidgetUpdatedBlock = { type: known }
      put(out, "at", num(ctx, obj, "at", path, { min: 0, integer: true }))
      put(out, "by", str(ctx, obj, "by", path))
      return out.at === undefined && out.by === undefined ? undefined : out
    }
    case "caption": {
      const title = str(ctx, obj, "title", path, { required: true })
      if (title === undefined) return undefined
      const out: WidgetCaptionBlock = { type: known, title }
      put(out, "detail", str(ctx, obj, "detail", path))
      return out
    }
    case "ring": {
      const def = ring(ctx, obj, path)
      return def === undefined ? undefined : { type: known, ...def }
    }
    case "cta": {
      const icon = oneOf(ctx, obj, "icon", path, widgetIcons, true)
      const text = str(ctx, obj, "text", path, { required: true })
      const label = str(ctx, obj, "label", path, { required: true })
      const action = id(ctx, obj, "action", path)
      if (icon === undefined || text === undefined || label === undefined || action === undefined) return undefined
      const out: WidgetCtaBlock = { type: known, icon, text, label, action }
      put(out, "fields", fields(ctx, obj, path))
      return out
    }
    case "shortcuts": {
      const raw = array(ctx, obj, "items", path, maxShortcuts, true)
      if (!raw) return undefined
      return {
        type: known,
        items: each(
          ctx,
          raw,
          at(path, "items"),
          (item, where) => shortcut(ctx, item, where),
          (s) => s.id,
        ),
      }
    }
    case "gallery": {
      const raw = array(ctx, obj, "items", path, maxGalleryItems, true)
      if (!raw) return undefined
      return {
        type: known,
        items: each(
          ctx,
          raw,
          at(path, "items"),
          (item, where) => shot(ctx, item, where),
          (s) => s.id,
        ),
      }
    }
    case "wallet": {
      const raw = child(ctx, obj, "pass", path, true)
      if (!raw) return undefined
      const pass = passBody(ctx, raw, at(path, "pass"))
      return pass === undefined ? undefined : { type: known, pass }
    }
    default:
      return undefined
  }
}

function blocks(ctx: Ctx, items: readonly unknown[], path: string, depth: number): WidgetBlock[] {
  const out: WidgetBlock[] = []
  items.forEach((raw, index) => {
    const where = at(path, index)
    if (ctx.blocks >= maxBlocks) {
      ctx.add(where, "too_many_blocks")
      return
    }
    ctx.blocks += 1
    if (!isDict(raw)) {
      ctx.add(where, "type")
      ctx.add(where, "dropped")
      return
    }
    let block: WidgetBlock | undefined
    try {
      block = blockBody(ctx, raw, where, depth)
    } catch {
      ctx.add(where, "internal")
      return
    }
    if (block === undefined) ctx.add(where, "dropped")
    else out.push(block)
  })
  return out
}

function guarded<T>(
  input: unknown,
  options: WidgetParseOptions | undefined,
  parse: (ctx: Ctx, obj: Dict) => T | undefined,
): WidgetParseResult<T> {
  const ctx = new Ctx(options)
  try {
    if (!isDict(input)) {
      ctx.add("", "not_object")
      return { ok: false, errors: ctx.errors }
    }
    const value = get(input, "version")
    if (value !== widgetSchemaVersion) {
      ctx.add("version", value === undefined ? "required" : "version")
      return { ok: false, errors: ctx.errors }
    }
    const out = parse(ctx, input)
    return out === undefined ? { ok: false, errors: ctx.errors } : { ok: true, value: out, errors: ctx.errors }
  } catch {
    ctx.add("", "internal")
    return { ok: false, errors: ctx.errors }
  }
}

export function parseWidget(input: unknown, options?: WidgetParseOptions): WidgetParseResult<WidgetDefinition> {
  return guarded(input, options, (ctx, obj) => {
    const widgetId = id(ctx, obj, "id", "")
    const title = str(ctx, obj, "title", "", { required: true })
    if (widgetId === undefined || title === undefined) return undefined
    const out: WidgetDefinition = { version: 1, id: widgetId, title, blocks: [] }
    put(out, "icon", oneOf(ctx, obj, "icon", "", widgetIcons))
    put(out, "accent", oneOf(ctx, obj, "accent", "", widgetAccents))
    put(out, "tone", oneOf(ctx, obj, "tone", "", widgetTones))
    put(out, "size", oneOf(ctx, obj, "size", "", widgetSizes))
    put(out, "hideHeader", bool(ctx, obj, "hideHeader", ""))
    put(out, "flush", bool(ctx, obj, "flush", ""))
    put(out, "mono", bool(ctx, obj, "mono", ""))
    put(out, "maker", str(ctx, obj, "maker", ""))
    put(out, "updatedAt", num(ctx, obj, "updatedAt", "", { min: 0, integer: true }))
    const raw = array(ctx, obj, "blocks", "", maxBlocks)
    if (raw) out.blocks = blocks(ctx, raw, "blocks", 0)
    return out
  })
}

export function parseWalletPass(input: unknown, options?: WidgetParseOptions): WidgetParseResult<WalletPass> {
  return guarded(input, options, (ctx, obj) => {
    const body = passBody(ctx, obj, "")
    return body === undefined ? undefined : { version: 1, ...body }
  })
}

export function widgetBlockAt(widget: WidgetDefinition, path: string): WidgetBlock | undefined {
  const parts = path.split(".")
  if (parts.length > maxRowDepth * 2 + 2 || parts[0] !== "blocks") return undefined
  let level: readonly WidgetBlock[] = widget.blocks
  let found: WidgetBlock | undefined
  for (let index = 0; index < parts.length; index += 2) {
    if (parts[index] !== "blocks") return undefined
    const position = Number(parts[index + 1])
    if (!Number.isInteger(position) || position < 0) return undefined
    found = level[position]
    if (found === undefined) return undefined
    if (index + 2 < parts.length) {
      if (found.type !== "row") return undefined
      level = found.blocks
    }
  }
  return found
}
