import { parseWidget, type FaceSecret, type WidgetBlock, type WidgetDefinition, type WidgetSize } from "@popcan/ui"
import { blockIndex } from "../lib/widget-face"
import { isRecord } from "./card-props"

export interface PreviewData {
  id: string
  widget: WidgetDefinition
  draft: Record<string, unknown>
  replaces: boolean
  canSave: boolean
  hasActions: boolean
  imagesLeftOut: boolean
  /** Set for a widget shown as it is kept, not as a draft. */
  stored: boolean
  /** Why what is kept is older than its data. */
  stale: string
  /** It shows the weather, whose source is named. */
  weather: boolean
  /** What a view of a skill drew for each of its sizes; empty when one definition serves them all. */
  drawn: Partial<Record<WidgetSize, WidgetDefinition>>
}

const MAX_REASON = 600
const sizes = ["s", "m", "l", "w"] as const satisfies readonly WidgetSize[]

const MEDIA = "/media/"
const pictures = new Set(["src", "image", "blur"])
const MAX_DEPTH = 12
const idRe = /^[a-z0-9][a-z0-9-]{0,47}$/
const dataImage = /^data:image\/(?:png|jpeg);base64,[A-Za-z0-9+/]+={0,2}$/

// Outside the panel /media/ is closed, so a picture is swapped for the data URL that came with the card or left out.
export function withImages(
  value: unknown,
  images: Readonly<Record<string, string>>,
  left: { out: boolean },
  depth = 0,
): unknown {
  if (depth > MAX_DEPTH) return undefined
  if (Array.isArray(value)) return value.map((v) => withImages(v, images, left, depth + 1))
  if (!isRecord(value)) return value
  const out: [string, unknown][] = []
  for (const [key, v] of Object.entries(value)) {
    if (!pictures.has(key) || typeof v !== "string") {
      out.push([key, withImages(v, images, left, depth + 1)])
      continue
    }
    const id = v.startsWith(MEDIA) ? v.slice(MEDIA.length) : ""
    const url = Object.hasOwn(images, id) ? images[id] : undefined
    if (typeof url === "string" && dataImage.test(url)) out.push([key, url])
    else if (key !== "blur") left.out = true
  }
  return Object.fromEntries(out)
}

const runs = new Set(["button", "cta", "shortcuts", "prompt"])

function acts(blocks: readonly WidgetBlock[]): boolean {
  return blocks.some((b) => {
    if (b.type === "row") return acts(b.blocks)
    if (b.type === "gallery" || b.type === "scroll") return b.items.some((i) => i.action)
    if (b.type === "check" || b.type === "counter" || b.type === "choice") return b.action !== undefined
    return runs.has(b.type)
  })
}

function faceActs({ face }: WidgetDefinition): boolean {
  return [face, face?.s, face?.m, face?.l].some((part) => part?.buttons?.length || part?.rows?.some((r) => r.action))
}

// The author's draft holds the secret, so the preview opens it without asking the server; a code as its words.
export function draftSecret(draft: Record<string, unknown>, path: string): FaceSecret | undefined {
  const at = blockIndex(path)
  const block: unknown = at === undefined || !Array.isArray(draft.blocks) ? undefined : draft.blocks[at]
  const secret = isRecord(block) && isRecord(block.secret) ? block.secret : undefined
  const code = isRecord(secret?.code) ? secret.code.value : undefined
  const text = secret?.text ?? code
  return typeof text === "string" ? { text: text.slice(0, 160) } : undefined
}

/** Reads a widget_preview result; images is undefined in the panel, which may load /media/ itself. */
export function readPreview(data: unknown, images?: Readonly<Record<string, string>>): PreviewData | undefined {
  if (!isRecord(data) || typeof data.id !== "string" || !idRe.test(data.id) || !isRecord(data.draft)) return undefined
  const left = { out: false }
  const read = (view: unknown) => parseWidget(images ? withImages(view, images, left) : view)
  const parsed = read(data.view)
  if (!parsed.ok) return undefined
  const stored = data.saved === true
  const drawn: PreviewData["drawn"] = {}
  for (const size of sizes) {
    if (!stored || !isRecord(data.sizes) || !Object.hasOwn(data.sizes, size)) continue
    const one = read(data.sizes[size])
    if (one.ok) drawn[size] = one.value
  }
  return {
    id: data.id,
    widget: parsed.value,
    draft: data.draft,
    replaces: data.replaces === true,
    canSave: data.canSave === true && !stored,
    hasActions: acts(parsed.value.blocks) || faceActs(parsed.value),
    imagesLeftOut: left.out,
    stored,
    stale: typeof data.stale === "string" ? data.stale.slice(0, MAX_REASON) : "",
    weather: stored && data.weather === true,
    drawn,
  }
}
