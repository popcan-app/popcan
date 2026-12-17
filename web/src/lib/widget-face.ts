import {
  nextFaceValue,
  widgetBlockAt,
  type FaceSecret,
  type FaceTapValue,
  type FaceValue,
  type FaceValues,
  type WidgetDefinition,
} from "@popcan/ui"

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

/** The taps without what they opened; with a path only that one closes. */
export function concealed(taps: Taps, id?: string, path?: string): Taps {
  let next = taps
  for (const [widget, { at, values }] of Object.entries(taps))
    for (const [p, v] of Object.entries(values))
      if ((v.secret || v.opening) && (id ?? widget) === widget && (path ?? p) === p)
        next = withValue(next, widget, at, p, undefined)
  return next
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
