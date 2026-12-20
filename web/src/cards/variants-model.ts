import { parseWidget, type WidgetDefinition, type WidgetSize } from "@popcan/ui"
import { clip, isRecord, records } from "./card-props"

export const VARIANTS_CHOOSE = "variants_choose"

const SIZES = ["s", "m", "l", "w"] as const satisfies readonly WidgetSize[]
const MAX_VARIANTS = 3
const MAX_WIDGETS = 4
const MAX_PROBLEMS = 10
const slugRe = /^[a-z0-9][a-z0-9-]{0,47}$/
const actorRe = /^[a-z0-9][a-z0-9-]{0,47}$/

export interface DrawnWidget {
  name: string
  title: string
  sizes: Partial<Record<WidgetSize, WidgetDefinition>>
}

export interface DrawnVariant {
  n: number
  note: string
  error: string
  problems: string[]
  widgets: DrawnWidget[]
}

export interface VariantSet {
  slug: string
  actor: string
  variants: DrawnVariant[]
}

export interface VariantsCardData extends VariantSet {
  canChoose: boolean
}

function readWidget(raw: Record<string, unknown>): DrawnWidget | undefined {
  if (!isRecord(raw.sizes)) return undefined
  const sizes: DrawnWidget["sizes"] = {}
  for (const size of SIZES) {
    if (!Object.hasOwn(raw.sizes, size)) continue
    const parsed = parseWidget(raw.sizes[size])
    if (parsed.ok) sizes[size] = parsed.value
  }
  if (Object.keys(sizes).length === 0) return undefined
  return { name: clip(raw.name, 64), title: clip(raw.title, 80), sizes }
}

function readVariant(raw: Record<string, unknown>): DrawnVariant | undefined {
  const n = raw.n
  if (typeof n !== "number" || !Number.isInteger(n) || n < 1 || n > MAX_VARIANTS) return undefined
  const widgets = records(raw.widgets, MAX_WIDGETS)
    .map(readWidget)
    .filter((w) => w !== undefined)
  return {
    n,
    note: clip(raw.note, 200),
    error: clip(raw.error, 600),
    problems: records(raw.problems, MAX_PROBLEMS)
      .map((p) => clip(p.message, 300))
      .filter((m) => m !== ""),
    widgets,
  }
}

/** Reads a set of variants as the server keeps or answers it; anything it cannot read is left out. */
export function readVariantSet(raw: unknown): VariantSet | undefined {
  if (!isRecord(raw) || typeof raw.slug !== "string" || !slugRe.test(raw.slug)) return undefined
  if (typeof raw.actor !== "string" || !actorRe.test(raw.actor)) return undefined
  const variants = records(raw.variants, MAX_VARIANTS)
    .map(readVariant)
    .filter((v) => v !== undefined)
  const seen = new Set(variants.map((v) => v.n))
  if (variants.length === 0 || seen.size !== variants.length) return undefined
  return { slug: raw.slug, actor: raw.actor, variants }
}

/** Reads a variants_propose result: its card holds the set and whether this caller may choose. */
export function readVariants(data: unknown): VariantsCardData | undefined {
  const card = isRecord(data) ? data.card : undefined
  const set = readVariantSet(card)
  if (!set || !isRecord(card)) return undefined
  return { ...set, canChoose: card.canChoose === true }
}

/** A variant can be chosen only when it was drawn. */
export const choosable = (v: DrawnVariant): boolean => v.error === "" && v.widgets.length > 0
