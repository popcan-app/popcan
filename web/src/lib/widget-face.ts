import {
  nextFaceValue,
  widgetBlockAt,
  type ActionOutput,
  type FaceSecret,
  type FaceTapValue,
  type FaceValue,
  type FaceValues,
  type WidgetDefinition,
} from "@popcan/ui"

/** What a tap on a face sends to the skill function. */
export function tapParams(value: FaceTapValue): ActionOutput {
  switch (value.kind) {
    case "check":
      return { id: value.id, done: value.done }
    case "count":
      return value.undo ? { delta: value.delta, undo: true } : { delta: value.delta }
    case "choice":
      return { chosen: value.id }
    case "prompt":
      return { text: value.text }
    default:
      return { id: value.id }
  }
}

/** What the owner tapped since the widget was saved, by widget and by block; a newer widget forgets it. */
export type Taps = Readonly<Record<string, { at: number; values: FaceValues }>>

export function tapsOf(taps: Taps, id: string, at: number): FaceValues {
  const kept = taps[id]
  return kept && kept.at === at ? kept.values : {}
}

export function withValue(taps: Taps, id: string, at: number, path: string, value: FaceValue | undefined): Taps {
  const values = { ...tapsOf(taps, id, at) }
  if (value) values[path] = value
  else delete values[path]
  return { ...taps, [id]: { at, values } }
}

export function tapped(
  taps: Taps,
  id: string,
  at: number,
  widget: WidgetDefinition,
  path: string,
  value: FaceTapValue,
): Taps {
  const block = widgetBlockAt(widget, path)
  if (!block) return taps
  switch (block.type) {
    case "check":
    case "counter":
    case "choice":
    case "prompt":
      return withValue(taps, id, at, path, nextFaceValue(block, tapsOf(taps, id, at)[path], value))
    default:
      return taps
  }
}

/** Takes back one tap whose run could not start, without the taps made meanwhile. */
export function untapped(
  taps: Taps,
  id: string,
  at: number,
  path: string,
  value: FaceTapValue,
  before: FaceValue | undefined,
): Taps {
  const now = tapsOf(taps, id, at)[path]
  if (!now) return taps
  if (value.kind === "count" && now.count !== undefined)
    return withValue(taps, id, at, path, { ...now, count: Math.round((now.count - value.delta) * 1e6) / 1e6, last: 0 })
  if (value.kind === "check") {
    const { [value.id]: _now, ...others } = now.done ?? {}
    const was = before?.done?.[value.id]
    return withValue(taps, id, at, path, { ...now, done: was === undefined ? others : { ...others, [value.id]: was } })
  }
  return withValue(taps, id, at, path, before)
}

const isRecord = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v)

/** Reads the server's answer to a reveal: words, or a drawn code. */
export function readSecret(raw: unknown): FaceSecret | undefined {
  if (!isRecord(raw)) return undefined
  if (typeof raw.text === "string" && raw.text !== "") return { text: raw.text }
  const code = raw.code
  if (!isRecord(code) || typeof code.label !== "string") return undefined
  const { label, caption } = code
  const more = typeof caption === "string" ? { caption } : {}
  if (code.kind === "qr" && Array.isArray(code.modules) && code.modules.every((m) => typeof m === "string"))
    return { code: { kind: "qr", modules: code.modules, label, ...more } }
  if (code.kind === "barcode" && Array.isArray(code.bars) && code.bars.every((b) => typeof b === "number"))
    return { code: { kind: "barcode", bars: code.bars, label, ...more } }
  return undefined
}

export function blockIndex(path: string): number | undefined {
  const at = /^blocks\.(\d{1,2})$/.exec(path)?.[1]
  return at === undefined ? undefined : Number(at)
}

export function hasTimer(widget: WidgetDefinition): boolean {
  return widget.face !== undefined && widget.blocks.some((b) => b.type === "timer")
}
