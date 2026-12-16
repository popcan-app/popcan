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
import { fallbackOf, parseFace, parseFaceBlock } from "./face/parse"
import { faceBlockTypes, type FaceButtonDef, type FaceRowDef } from "./face/schema"
import {
  type WidgetParseResult,
  type Dict,
  type WidgetParseOptions,
  Ctx,
  reservedNames,
  at,
  isDict,
  get,
  str,
  id,
  num,
  bool,
  oneOf,
  array,
  child,
  url,
  put,
  each,
  numbers,
  strings,
  maxLabelLength,
  maxTextLength,
  maxNumber,
} from "./parse-core"

export {
  maxIdLength,
  maxLabelLength,
  maxTextLength,
  maxUrlLength,
  maxNumber,
  maxErrors,
  type WidgetErrorCode,
  type WidgetParseError,
  type WidgetParseOptions,
  type WidgetParseResult,
  isWidgetId,
  safeImageUrl,
  widgetImagePathPrefix,
} from "./parse-core"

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
  const faceType = faceBlockTypes.find((item) => item === known)
  if (faceType !== undefined) return parseFaceBlock(ctx, obj, path, faceType)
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
    if (block === undefined) {
      const fallback = fallbackOf(ctx, raw, where)
      if (fallback === undefined) ctx.add(where, "dropped")
      else out.push({ type: "text", text: fallback })
    } else out.push(block)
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
    const face = child(ctx, obj, "face", "")
    if (face) out.face = parseFace(ctx, face, "face", { fields, code: codeDef })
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

const facePath = /^face(?:\.([sml]))?\.(rows|buttons)\.(\d{1,2})$/

/** The button or the row of a face at the path a tap reports. */
export function widgetFaceEntryAt(widget: WidgetDefinition, path: string): FaceButtonDef | FaceRowDef | undefined {
  const match = facePath.exec(path)
  if (!match || !widget.face) return undefined
  const part = match[1] === undefined ? widget.face : widget.face[match[1] as "s" | "m" | "l"]
  return (match[2] === "rows" ? part?.rows : part?.buttons)?.[Number(match[3])]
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
