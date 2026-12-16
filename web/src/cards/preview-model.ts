import { parseWidget, type WidgetBlock, type WidgetDefinition } from "@popcan/ui"
import { isRecord } from "./card-props"

export interface PreviewData {
  id: string
  widget: WidgetDefinition
  draft: Record<string, unknown>
  replaces: boolean
  canSave: boolean
  hasActions: boolean
  imagesLeftOut: boolean
}

const MEDIA = "/media/"
const MAX_DEPTH = 12
const idRe = /^[a-z0-9][a-z0-9-]{0,47}$/
const dataImage = /^data:image\/(?:png|jpeg);base64,[A-Za-z0-9+/]+={0,2}$/

// Outside the panel /media/ is closed, so a picture is swapped for the data URL that came with the card or left out.
function withImages(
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
    if ((key !== "src" && key !== "image") || typeof v !== "string") {
      out.push([key, withImages(v, images, left, depth + 1)])
      continue
    }
    const id = v.startsWith(MEDIA) ? v.slice(MEDIA.length) : ""
    const url = Object.hasOwn(images, id) ? images[id] : undefined
    if (typeof url === "string" && dataImage.test(url)) out.push([key, url])
    else left.out = true
  }
  return Object.fromEntries(out)
}

function acts(blocks: readonly WidgetBlock[]): boolean {
  return blocks.some((b) => {
    if (b.type === "row") return acts(b.blocks)
    if (b.type === "gallery") return b.items.some((i) => i.action)
    return b.type === "button" || b.type === "cta" || b.type === "shortcuts"
  })
}

/** Reads a widget_preview result; images is undefined in the panel, which may load /media/ itself. */
export function readPreview(data: unknown, images?: Readonly<Record<string, string>>): PreviewData | undefined {
  if (!isRecord(data) || typeof data.id !== "string" || !idRe.test(data.id) || !isRecord(data.draft)) return undefined
  const left = { out: false }
  const parsed = parseWidget(images ? withImages(data.view, images, left) : data.view)
  if (!parsed.ok) return undefined
  return {
    id: data.id,
    widget: parsed.value,
    draft: data.draft,
    replaces: data.replaces === true,
    canSave: data.canSave === true,
    hasActions: acts(parsed.value.blocks),
    imagesLeftOut: left.out,
  }
}
