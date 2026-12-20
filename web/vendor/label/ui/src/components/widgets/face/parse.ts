import { widgetArt } from "@popcan/tokens/widget-art"
import { isWidgetColor, widgetPaletteNames } from "@popcan/tokens/widgets"
import {
  array,
  at,
  bool,
  child,
  each,
  get,
  id,
  isDict,
  maxLabelLength,
  maxNumber,
  maxTextLength,
  num,
  numbers,
  oneOf,
  put,
  str,
  strings,
  url,
  type Ctx,
  type Dict,
} from "../parse-core"
import type { WidgetCodeDef, WidgetFieldDef } from "../schema"
import { faceIconPaths, materialIcons } from "./icons"
import { cleanPath } from "./path"
import {
  faceFigures,
  faceLayouts,
  facePictureKinds,
  faceScenes,
  faceShows,
  faceTones,
  faceWordCaps,
  maxDrawChars,
  maxDrawShapes,
  maxDrawWidth,
  maxFaceButtons,
  maxFaceChecks,
  maxFaceGridColumns,
  maxFaceGridRows,
  maxFaceImages,
  maxFaceLevel,
  maxFaceMarks,
  maxFaceName,
  maxFaceOptions,
  maxFaceParts,
  maxFacePoints,
  maxFaceRows,
  maxFaceScroll,
  maxFaceShort,
  maxFaceSteps,
  maxFaceStreets,
  maxFaceTag,
  maxFaceValues,
  type FaceBlockType,
  type FaceButtonDef,
  type FaceDrawDef,
  type FaceDrawShape,
  type FaceFigureDef,
  type FaceFigureName,
  type FaceFocus,
  type FaceIconName,
  type FaceImageDef,
  type FaceItemDef,
  type FaceMapDef,
  type FacePhotoDef,
  type FacePictureDef,
  type FaceRowDef,
  type FaceSizeDef,
  type FaceWords,
  type WidgetArtName,
  type WidgetCheckBlock,
  type WidgetChoiceBlock,
  type WidgetCounterBlock,
  type WidgetFaceBlock,
  type WidgetFaceDef,
  type WidgetPromptBlock,
  type WidgetTimerBlock,
} from "./schema"

export const faceIcons = [...(Object.keys(faceIconPaths) as FaceIconName[]), ...materialIcons]
export const faceArts = Object.keys(widgetArt) as WidgetArtName[]
export const facePalettes = widgetPaletteNames

export interface FaceParsers {
  fields: (ctx: Ctx, obj: Dict, path: string) => WidgetFieldDef[] | undefined
  code: (ctx: Ctx, obj: Dict, path: string) => WidgetCodeDef | undefined
}

export const faceFigureNeeds: Record<FaceFigureName, readonly (keyof FaceFigureDef)[]> = {
  ring: ["value"],
  gauge: ["value"],
  bars: ["values"],
  curve: ["values"],
  dots: ["value", "max"],
  pills: ["value", "max"],
  week: ["values"],
  month: ["value", "max"],
  clock: ["value"],
  grid: ["grid"],
  stack: ["parts"],
  mosaic: ["parts"],
  pie: ["parts"],
  sun: ["value"],
  moon: ["value"],
  flight: ["value"],
  tide: ["value"],
  day: ["spans"],
  range: ["ranges"],
  seats: ["value", "max"],
  doors: ["value", "max"],
  coaches: ["value", "max"],
  sound: ["value"],
}

const small = { min: 0, max: maxNumber }

function focus(ctx: Ctx, obj: Dict, path: string): FaceFocus | undefined {
  const raw = child(ctx, obj, "focus", path)
  if (!raw) return undefined
  const where = at(path, "focus")
  const x = num(ctx, raw, "x", where, { required: true, min: 0, max: 100 })
  const y = num(ctx, raw, "y", where, { required: true, min: 0, max: 100 })
  return x === undefined || y === undefined ? undefined : { x, y }
}

function grid(ctx: Ctx, obj: Dict, path: string, required: boolean): number[][] | undefined {
  const raw = array(ctx, obj, "grid", path, maxFaceGridRows, required)
  if (!raw) return undefined
  const rows: number[][] = []
  for (const [index, row] of raw.entries()) {
    const where = at(at(path, "grid"), index)
    if (!Array.isArray(row) || row.length === 0 || row.length > maxFaceGridColumns) {
      ctx.add(where, Array.isArray(row) && row.length > 0 ? "too_many" : "type")
      return undefined
    }
    if (rows[0] !== undefined && rows[0].length !== row.length) {
      ctx.add(where, "invalid")
      return undefined
    }
    const levels = row.map((v: unknown) => (typeof v === "number" ? v : Number.NaN))
    if (levels.some((v) => !Number.isInteger(v) || v < 0 || v > maxFaceLevel)) {
      ctx.add(where, "range")
      return undefined
    }
    rows.push(levels)
  }
  if (rows.length === 0) {
    ctx.add(at(path, "grid"), "required")
    return undefined
  }
  return rows
}

function figure(ctx: Ctx, obj: Dict, path: string): FaceFigureDef | undefined {
  const name = oneOf(ctx, obj, "figure", path, faceFigures, true)
  const label = str(ctx, obj, "label", path, { required: true })
  if (name === undefined || label === undefined) return undefined
  const out: FaceFigureDef = { kind: "figure", figure: name, label }
  put(out, "value", num(ctx, obj, "value", path))
  put(out, "max", num(ctx, obj, "max", path, small))
  if (get(obj, "values") !== undefined)
    put(out, "values", numbers(ctx, obj, "values", path, maxFaceValues, -maxNumber, maxNumber))
  put(out, "target", num(ctx, obj, "target", path))
  put(out, "labels", strings(ctx, obj, "labels", path, maxFaceMarks, maxFaceTag))
  if (get(obj, "marks") !== undefined)
    put(out, "marks", numbers(ctx, obj, "marks", path, maxFaceMarks, 0, maxFaceValues, true))
  const parts = array(ctx, obj, "parts", path, maxFaceParts)
  if (parts)
    out.parts = each(ctx, parts, at(path, "parts"), (raw, where) => {
      const partLabel = str(ctx, raw, "label", where, { cap: maxFaceName, required: true })
      const value = num(ctx, raw, "value", where, { required: true, ...small })
      if (partLabel === undefined || value === undefined) return undefined
      const part = { label: partLabel, value }
      put(
        part as NonNullable<FaceFigureDef["parts"]>[number],
        "text",
        str(ctx, raw, "text", where, { cap: maxFaceShort }),
      )
      put(part as NonNullable<FaceFigureDef["parts"]>[number], "tone", oneOf(ctx, raw, "tone", where, faceTones))
      return part
    })
  if (get(obj, "grid") !== undefined) put(out, "grid", grid(ctx, obj, path, false))
  const spans = array(ctx, obj, "spans", path, maxFaceParts)
  if (spans)
    out.spans = each(ctx, spans, at(path, "spans"), (raw, where) => {
      const from = num(ctx, raw, "from", where, { required: true, min: 0, max: 24 })
      const to = num(ctx, raw, "to", where, { required: true, min: 0, max: 24 })
      if (from === undefined || to === undefined) return undefined
      if (to <= from) {
        ctx.add(at(where, "to"), "range")
        return undefined
      }
      const span: NonNullable<FaceFigureDef["spans"]>[number] = { from, to }
      put(span, "tone", oneOf(ctx, raw, "tone", where, faceTones))
      return span
    })
  const ranges = array(ctx, obj, "ranges", path, maxFaceParts)
  if (ranges)
    out.ranges = each(ctx, ranges, at(path, "ranges"), (raw, where) => {
      const rangeLabel = str(ctx, raw, "label", where, { cap: maxFaceTag, required: true })
      const low = num(ctx, raw, "low", where, { required: true })
      const high = num(ctx, raw, "high", where, { required: true })
      return rangeLabel === undefined || low === undefined || high === undefined
        ? undefined
        : { label: rangeLabel, low, high }
    })
  put(out, "text", str(ctx, obj, "text", path, { cap: maxFaceShort }))
  put(out, "caption", str(ctx, obj, "caption", path, { cap: maxFaceShort }))
  const missing = faceFigureNeeds[name].find((key) => {
    const value = out[key]
    return value === undefined || (Array.isArray(value) && value.length === 0)
  })
  if (missing !== undefined) {
    ctx.add(at(path, missing), "required")
    return undefined
  }
  return out
}

function hex(ctx: Ctx, obj: Dict, key: string, path: string): string | undefined {
  const raw = str(ctx, obj, key, path, { cap: 7 })
  if (raw === undefined) return undefined
  if (isWidgetColor(raw)) return raw
  ctx.add(at(path, key), "invalid")
  return undefined
}

function photo(ctx: Ctx, obj: Dict, path: string): FacePhotoDef | undefined {
  const src = url(ctx, obj, "src", path, true)
  const alt = str(ctx, obj, "alt", path, { required: true })
  if (src === undefined || alt === undefined) return undefined
  const out: FacePhotoDef = { kind: "photo", src, alt }
  put(out, "focus", focus(ctx, obj, path))
  put(out, "zoom", num(ctx, obj, "zoom", path, { min: 1, max: 4 }))
  put(out, "chip", str(ctx, obj, "chip", path, { cap: maxFaceShort }))
  put(out, "blur", url(ctx, obj, "blur", path))
  put(out, "light", hex(ctx, obj, "light", path))
  put(out, "dark", hex(ctx, obj, "dark", path))
  put(out, "average", hex(ctx, obj, "average", path))
  return out
}

interface Budget {
  points: number
}

function line(ctx: Ctx, raw: unknown, path: string, budget: Budget, min: number): number[] | undefined {
  if (!Array.isArray(raw) || raw.length < min * 2 || raw.length % 2 !== 0) {
    ctx.add(path, Array.isArray(raw) ? "invalid" : "type")
    return undefined
  }
  budget.points += raw.length / 2
  if (budget.points > maxFacePoints) {
    ctx.add(path, "too_many")
    return undefined
  }
  const out: number[] = []
  for (let i = 0; i < raw.length; i += 1) {
    const v: unknown = raw[i]
    if (typeof v !== "number" || !Number.isFinite(v) || Math.abs(v) > (i % 2 === 0 ? 85 : 180)) {
      ctx.add(path, "range")
      return undefined
    }
    out.push(v)
  }
  return out
}

function map(ctx: Ctx, obj: Dict, path: string): FaceMapDef | undefined {
  const source = oneOf(ctx, obj, "source", path, ["openstreetmap"] as const, true)
  const label = str(ctx, obj, "label", path, { required: true })
  const raw = array(ctx, obj, "streets", path, maxFaceStreets, true)
  if (source === undefined || label === undefined || !raw) return undefined
  const budget = { points: 0 }
  const out: FaceMapDef = { kind: "map", source, label, streets: [] }
  out.streets = each(ctx, raw, at(path, "streets"), (street, where) => {
    const points = line(ctx, get(street, "line"), at(where, "line"), budget, 2)
    if (!points) return undefined
    const item: FaceMapDef["streets"][number] = { line: points }
    put(item, "width", num(ctx, street, "width", where, { min: 0, max: 3, integer: true }))
    return item
  })
  const parks = array(ctx, obj, "parks", path, maxFaceStreets)
  if (parks)
    out.parks = parks.flatMap((park, index) => {
      const points = line(ctx, park, at(at(path, "parks"), index), budget, 3)
      return points ? [points] : []
    })
  if (get(obj, "route") !== undefined) put(out, "route", line(ctx, get(obj, "route"), at(path, "route"), budget, 2))
  put(out, "done", num(ctx, obj, "done", path, { min: 0, max: 1 }))
  put(out, "here", oneOf(ctx, obj, "here", path, faceIcons))
  put(out, "end", oneOf(ctx, obj, "end", path, faceIcons))
  if (out.streets.length === 0 && out.route === undefined) {
    ctx.add(at(path, "streets"), "required")
    return undefined
  }
  return out
}

function image(ctx: Ctx, obj: Dict, path: string): FaceImageDef | undefined {
  const src = url(ctx, obj, "src", path, true)
  const alt = str(ctx, obj, "alt", path, { required: true })
  if (src === undefined || alt === undefined) return undefined
  const out: FaceImageDef = { src, alt }
  put(out, "focus", focus(ctx, obj, path))
  put(out, "tag", str(ctx, obj, "tag", path, { cap: maxFaceShort }))
  return out
}

function picture(ctx: Ctx, obj: Dict, path: string): FacePictureDef | undefined {
  const kind = oneOf(ctx, obj, "kind", path, facePictureKinds, true)
  switch (kind) {
    case "figure":
      return figure(ctx, obj, path)
    case "icon": {
      const icon = oneOf(ctx, obj, "icon", path, faceIcons, true)
      if (icon === undefined) return undefined
      const out: FacePictureDef = { kind, icon }
      put(out, "tone", oneOf(ctx, obj, "tone", path, faceTones))
      return out
    }
    case "art": {
      const art = oneOf(ctx, obj, "art", path, faceArts, true)
      if (art === undefined) return undefined
      const out: FacePictureDef = { kind, art }
      put(out, "ground", bool(ctx, obj, "ground", path))
      return out
    }
    case "scene": {
      const scene = oneOf(ctx, obj, "scene", path, faceScenes, true)
      if (scene === undefined) return undefined
      const out: FacePictureDef = { kind, scene }
      put(out, "stamp", str(ctx, obj, "stamp", path, { cap: maxFaceTag }))
      return out
    }
    case "photo":
      return photo(ctx, obj, path)
    case "images": {
      const raw = array(ctx, obj, "images", path, maxFaceImages, true)
      const images = raw ? each(ctx, raw, at(path, "images"), (item, where) => image(ctx, item, where)) : []
      return images.length > 0 ? { kind, images } : undefined
    }
    case "map":
      return map(ctx, obj, path)
    case "draw":
      return drawing(ctx, obj, path)
    default:
      return undefined
  }
}

function drawShape(ctx: Ctx, obj: Dict, path: string): FaceDrawShape | undefined {
  const raw = get(obj, "d")
  const where = at(path, "d")
  if (typeof raw !== "string") {
    ctx.add(where, raw === undefined || raw === null ? "required" : "type")
    return undefined
  }
  const d = cleanPath(raw, { chars: maxDrawChars, commands: maxDrawChars / 2 })
  if (d === undefined) {
    ctx.add(where, raw.length > maxDrawChars ? "too_long" : "invalid")
    return undefined
  }
  const out: FaceDrawShape = { d }
  put(out, "fill", oneOf(ctx, obj, "fill", path, faceTones))
  put(out, "stroke", oneOf(ctx, obj, "stroke", path, faceTones))
  put(out, "width", num(ctx, obj, "width", path, { min: 0.5, max: maxDrawWidth }))
  for (const key of ["fill", "stroke", "width"] as const) {
    const given = get(obj, key)
    if (given !== undefined && given !== null && out[key] === undefined) return undefined
  }
  if (out.fill === undefined && out.stroke === undefined) out.fill = "accent"
  return out
}

function drawing(ctx: Ctx, obj: Dict, path: string): FaceDrawDef | undefined {
  const raw = get(obj, "shapes")
  if (Array.isArray(raw) && raw.length > maxDrawShapes) {
    ctx.add(at(path, "shapes"), "too_many")
    return undefined
  }
  const list = array(ctx, obj, "shapes", path, maxDrawShapes, true)
  if (!list) return undefined
  const shapes = each(ctx, list, at(path, "shapes"), (item, where) => drawShape(ctx, item, where))
  if (shapes.length !== list.length || shapes.length === 0) return undefined
  if (shapes.reduce((n, shape) => n + shape.d.length, 0) > maxDrawChars) {
    ctx.add(at(path, "shapes"), "too_long")
    return undefined
  }
  const out: FaceDrawDef = { kind: "draw", shapes }
  put(out, "label", str(ctx, obj, "label", path, { cap: maxFaceName }))
  return out
}

function faceRow(ctx: Ctx, obj: Dict, path: string): FaceRowDef | undefined {
  const title = str(ctx, obj, "title", path, { required: true })
  if (title === undefined) return undefined
  const out: FaceRowDef = { title }
  put(out, "short", str(ctx, obj, "short", path, { cap: maxFaceShort }))
  put(out, "detail", str(ctx, obj, "detail", path))
  put(out, "value", str(ctx, obj, "value", path, { cap: maxFaceName }))
  put(out, "tag", str(ctx, obj, "tag", path, { cap: maxFaceTag }))
  put(out, "icon", oneOf(ctx, obj, "icon", path, faceIcons))
  put(out, "image", url(ctx, obj, "image", path))
  put(out, "initials", str(ctx, obj, "initials", path, { cap: 2 }))
  put(out, "progress", num(ctx, obj, "progress", path, { min: 0, max: 1 }))
  put(out, "done", bool(ctx, obj, "done", path))
  put(out, "strong", bool(ctx, obj, "strong", path))
  put(out, "off", bool(ctx, obj, "off", path))
  if (get(obj, "action") !== undefined) put(out, "action", id(ctx, obj, "action", path))
  return out
}

function faceButton(ctx: Ctx, obj: Dict, path: string, parsers: FaceParsers): FaceButtonDef | undefined {
  const label = str(ctx, obj, "label", path, { cap: maxFaceName, required: true })
  const action = id(ctx, obj, "action", path)
  if (label === undefined || action === undefined) return undefined
  const out: FaceButtonDef = { label, action }
  put(out, "short", str(ctx, obj, "short", path, { cap: maxFaceShort }))
  put(out, "icon", oneOf(ctx, obj, "icon", path, faceIcons))
  put(out, "quiet", bool(ctx, obj, "quiet", path))
  put(out, "fields", parsers.fields(ctx, obj, path))
  return out
}

function words(ctx: Ctx, obj: Dict, path: string, out: FaceWords) {
  for (const key of ["label", "big", "title", "detail", "note"] as const)
    put(out, key, str(ctx, obj, key, path, { cap: faceWordCaps[key] }))
}

function lists(ctx: Ctx, obj: Dict, path: string, parsers: FaceParsers, out: FaceSizeDef) {
  const rows = array(ctx, obj, "rows", path, maxFaceRows)
  if (rows) out.rows = each(ctx, rows, at(path, "rows"), (raw, where) => faceRow(ctx, raw, where))
  const buttons = array(ctx, obj, "buttons", path, maxFaceButtons)
  if (buttons)
    out.buttons = each(ctx, buttons, at(path, "buttons"), (raw, where) => faceButton(ctx, raw, where, parsers))
}

export function parseFace(ctx: Ctx, obj: Dict, path: string, parsers: FaceParsers): WidgetFaceDef {
  const out: WidgetFaceDef = {}
  words(ctx, obj, path, out)
  lists(ctx, obj, path, parsers, out)
  put(out, "layout", oneOf(ctx, obj, "layout", path, faceLayouts))
  put(out, "palette", oneOf(ctx, obj, "palette", path, facePalettes))
  put(out, "color", hex(ctx, obj, "color", path))
  put(out, "alert", bool(ctx, obj, "alert", path))
  put(out, "rowsTitle", str(ctx, obj, "rowsTitle", path, { cap: maxFaceName }))
  put(out, "empty", str(ctx, obj, "empty", path, { cap: maxFaceName }))
  const pictureRaw = child(ctx, obj, "picture", path)
  if (pictureRaw) {
    const value = picture(ctx, pictureRaw, at(path, "picture"))
    if (value === undefined) ctx.add(at(path, "picture"), "dropped")
    put(out, "picture", value)
  }
  const codeRaw = child(ctx, obj, "code", path)
  if (codeRaw && out.layout !== "code") ctx.add(at(path, "code"), "invalid")
  else if (codeRaw) put(out, "code", parsers.code(ctx, codeRaw, at(path, "code")))
  for (const size of ["s", "m", "l"] as const) {
    const raw = child(ctx, obj, size, path)
    if (!raw) continue
    const part: FaceSizeDef = {}
    words(ctx, raw, at(path, size), part)
    lists(ctx, raw, at(path, size), parsers, part)
    put(part, "show", oneOf(ctx, raw, "show", at(path, size), faceShows))
    out[size] = part
  }
  return out
}

/** The action of a block that also works without one: undefined when it is absent, false when it cannot be read. */
function maybeAction(ctx: Ctx, obj: Dict, path: string): string | false | undefined {
  return get(obj, "action") === undefined ? undefined : (id(ctx, obj, "action", path) ?? false)
}

function named(ctx: Ctx, obj: Dict, path: string, out: { id?: string; action?: string }, action: string | undefined) {
  put(out, "action", action)
  if (get(obj, "id") !== undefined) put(out, "id", id(ctx, obj, "id", path))
}

function scrollItem(ctx: Ctx, obj: Dict, path: string): FaceItemDef | undefined {
  const itemId = id(ctx, obj, "id", path)
  const title = str(ctx, obj, "title", path, { required: true })
  if (itemId === undefined || title === undefined) return undefined
  const out: FaceItemDef = { id: itemId, title }
  put(out, "detail", str(ctx, obj, "detail", path))
  put(out, "value", str(ctx, obj, "value", path, { cap: maxFaceName }))
  put(out, "image", url(ctx, obj, "image", path))
  if (get(obj, "action") !== undefined) put(out, "action", id(ctx, obj, "action", path))
  return out
}

const byId = (x: { id: string }) => x.id

function blockBody(ctx: Ctx, obj: Dict, path: string, type: FaceBlockType): WidgetFaceBlock | undefined {
  const label = str(ctx, obj, "label", path, {
    cap: maxFaceName,
    required: type !== "scroll" && type !== "check" && type !== "steps",
  })
  switch (type) {
    case "scroll": {
      const raw = array(ctx, obj, "items", path, maxFaceScroll, true)
      if (!raw) return undefined
      const items = each(ctx, raw, at(path, "items"), (x, where) => scrollItem(ctx, x, where), byId)
      const out: WidgetFaceBlock = { type, items }
      put(out, "label", label)
      put(out, "empty", str(ctx, obj, "empty", path, { cap: maxFaceName }))
      return out
    }
    case "check": {
      const raw = array(ctx, obj, "items", path, maxFaceChecks, true)
      const action = maybeAction(ctx, obj, path)
      if (!raw || action === false) return undefined
      const items = each(
        ctx,
        raw,
        at(path, "items"),
        (x, where) => {
          const itemId = id(ctx, x, "id", where)
          const title = str(ctx, x, "title", where, { required: true })
          if (itemId === undefined || title === undefined) return undefined
          const out: { id: string; title: string; detail?: string; done?: boolean } = { id: itemId, title }
          put(out, "detail", str(ctx, x, "detail", where))
          put(out, "done", bool(ctx, x, "done", where))
          return out
        },
        byId,
      )
      const out: WidgetCheckBlock = { type, items }
      named(ctx, obj, path, out, action)
      put(out, "label", label)
      put(out, "empty", str(ctx, obj, "empty", path, { cap: maxFaceName }))
      return out
    }
    case "counter": {
      const value = num(ctx, obj, "value", path, { required: true })
      const action = maybeAction(ctx, obj, path)
      if (label === undefined || value === undefined || action === false) return undefined
      const out: WidgetCounterBlock = { type, label, value }
      named(ctx, obj, path, out, action)
      put(out, "undo", num(ctx, obj, "undo", path))
      put(out, "step", num(ctx, obj, "step", path, small))
      put(out, "goal", num(ctx, obj, "goal", path, small))
      put(out, "unit", str(ctx, obj, "unit", path, { cap: maxFaceShort }))
      return out
    }
    case "choice": {
      const raw = array(ctx, obj, "options", path, maxFaceOptions, true)
      const action = maybeAction(ctx, obj, path)
      if (label === undefined || !raw || action === false) return undefined
      const options = each(
        ctx,
        raw,
        at(path, "options"),
        (x, where) => {
          const optionId = id(ctx, x, "id", where)
          const optionLabel = str(ctx, x, "label", where, { cap: maxFaceName, required: true })
          return optionId === undefined || optionLabel === undefined ? undefined : { id: optionId, label: optionLabel }
        },
        byId,
      )
      if (options.length < 2) {
        ctx.add(at(path, "options"), "required")
        return undefined
      }
      const out: WidgetChoiceBlock = { type, label, options }
      named(ctx, obj, path, out, action)
      const chosen = get(obj, "chosen") === undefined ? undefined : id(ctx, obj, "chosen", path)
      if (chosen !== undefined && !options.some((o) => o.id === chosen)) ctx.add(at(path, "chosen"), "enum")
      else put(out, "chosen", chosen)
      return out
    }
    case "prompt": {
      const button = str(ctx, obj, "button", path, { cap: maxFaceShort, required: true })
      const to = str(ctx, obj, "to", path, { cap: maxFaceName, required: true })
      const action = id(ctx, obj, "action", path)
      if (label === undefined || button === undefined || to === undefined || action === undefined) return undefined
      const out: WidgetPromptBlock = { type, label, button, to, action }
      put(out, "placeholder", str(ctx, obj, "placeholder", path, { cap: maxFaceName }))
      put(out, "via", str(ctx, obj, "via", path, { cap: maxFaceName }))
      put(out, "maxLength", num(ctx, obj, "maxLength", path, { min: 1, max: maxTextLength, integer: true }))
      return out
    }
    case "reveal": {
      const button = str(ctx, obj, "button", path, { cap: maxFaceShort, required: true })
      const shape = oneOf(ctx, obj, "shape", path, ["text", "code"] as const, true)
      return label === undefined || button === undefined || shape === undefined
        ? undefined
        : { type, label, button, shape }
    }
    case "timer": {
      if (label === undefined) return undefined
      const out: WidgetTimerBlock = { type, label }
      put(out, "ends", num(ctx, obj, "ends", path, { min: 0, integer: true }))
      put(out, "starts", num(ctx, obj, "starts", path, { min: 0, integer: true }))
      put(out, "total", num(ctx, obj, "total", path, { min: 1, max: 31_536_000, integer: true }))
      put(out, "done", str(ctx, obj, "done", path, { cap: maxFaceShort }))
      if ((out.ends === undefined) === (out.starts === undefined)) {
        ctx.add(at(path, "ends"), "required")
        return undefined
      }
      return out
    }
    case "steps": {
      const raw = array(ctx, obj, "items", path, maxFaceSteps, true)
      const current = num(ctx, obj, "at", path, { required: true, min: 0, max: maxFaceSteps, integer: true })
      if (!raw || current === undefined) return undefined
      const items = each(ctx, raw, at(path, "items"), (x, where) => {
        const stepLabel = str(ctx, x, "label", where, { cap: maxFaceName, required: true })
        if (stepLabel === undefined) return undefined
        const out: { label: string; icon?: FaceIconName; detail?: string } = { label: stepLabel }
        put(out, "icon", oneOf(ctx, x, "icon", where, faceIcons))
        put(out, "detail", str(ctx, x, "detail", where, { cap: maxFaceName }))
        return out
      })
      if (items.length < 2) {
        ctx.add(at(path, "items"), "required")
        return undefined
      }
      const out: WidgetFaceBlock = { type, items, at: Math.min(current, items.length) }
      put(out, "label", label)
      return out
    }
    case "heatmap": {
      const cells = grid(ctx, obj, path, true)
      if (label === undefined || !cells) return undefined
      const out: WidgetFaceBlock = { type, label, grid: cells }
      put(out, "rows", strings(ctx, obj, "rows", path, maxFaceGridRows, maxFaceShort))
      put(out, "columns", strings(ctx, obj, "columns", path, maxFaceGridColumns, maxFaceTag))
      return out
    }
    default: {
      const raw = array(ctx, obj, "parts", path, maxFaceParts, true)
      if (label === undefined || !raw) return undefined
      const parts = each(
        ctx,
        raw,
        at(path, "parts"),
        (x, where) => {
          const partId = id(ctx, x, "id", where)
          const partLabel = str(ctx, x, "label", where, { cap: maxFaceName, required: true })
          const value = num(ctx, x, "value", where, { required: true, ...small })
          if (partId === undefined || partLabel === undefined || value === undefined) return undefined
          const out: { id: string; label: string; value: number; text?: string; done?: boolean } = {
            id: partId,
            label: partLabel,
            value,
          }
          put(out, "text", str(ctx, x, "text", where, { cap: maxFaceShort }))
          put(out, "done", bool(ctx, x, "done", where))
          return out
        },
        byId,
      )
      if (parts.length === 0) {
        ctx.add(at(path, "parts"), "required")
        return undefined
      }
      return { type, label, parts }
    }
  }
}

export function parseFaceBlock(ctx: Ctx, obj: Dict, path: string, type: FaceBlockType): WidgetFaceBlock | undefined {
  const out = blockBody(ctx, obj, path, type)
  if (out) put(out, "fallback", str(ctx, obj, "fallback", path, { cap: maxLabelLength }))
  return out
}

export function fallbackOf(ctx: Ctx, raw: unknown, path: string): string | undefined {
  return isDict(raw) && typeof get(raw, "fallback") === "string"
    ? str(ctx, raw, "fallback", path, { cap: maxLabelLength })
    : undefined
}
