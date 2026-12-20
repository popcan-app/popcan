import { parseWidget, type WidgetDefinition, type WidgetSize } from "@popcan/ui"
import type { PageBlock } from "../api/api.gen"
import { clip, isRecord, records } from "./card-props"
import { readPageBlocks } from "./live-model"

export const VARIANTS_CHOOSE = "variants_choose"

const SIZES = ["s", "m", "l", "w"] as const satisfies readonly WidgetSize[]
const MAX_VARIANTS = 3
const MAX_WIDGETS = 4
const MAX_PAGES = 4
const MAX_PROBLEMS = 10
const slugRe = /^[a-z0-9][a-z0-9-]{0,47}$/
const actorRe = /^[a-z0-9][a-z0-9-]{0,47}$/
const commitRe = /^[0-9a-f]{40}$/

export interface DrawnWidget {
  name: string
  title: string
  sizes: Partial<Record<WidgetSize, WidgetDefinition>>
}

export interface DrawnPage {
  name: string
  title: string
  blocks: PageBlock[]
}

export interface DrawnVariant {
  n: number
  note: string
  error: string
  problems: string[]
  widgets: DrawnWidget[]
  pages: DrawnPage[]
  /** The variant as it is kept; a choice names it, and is refused once the variant is no longer the one shown. */
  commit: string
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

function readPage(raw: Record<string, unknown>): DrawnPage | undefined {
  if (!isRecord(raw.page) || typeof raw.name !== "string" || raw.name === "") return undefined
  return {
    name: clip(raw.name, 64),
    title: clip(raw.title, 200) || clip(raw.page.title, 200) || clip(raw.name, 64),
    blocks: readPageBlocks(raw.page.blocks),
  }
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
    pages: records(raw.pages, MAX_PAGES)
      .map(readPage)
      .filter((p) => p !== undefined),
    commit: typeof raw.commit === "string" && commitRe.test(raw.commit) ? raw.commit : "",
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

/** A variant can be chosen only when it was drawn and the server named it. */
export const choosable = (v: DrawnVariant): boolean =>
  v.error === "" && v.commit !== "" && (v.widgets.length > 0 || v.pages.length > 0)

/** What a choice sends: the variant as it was shown, so a card that went stale is refused. */
export const chooseArgs = (set: VariantSet, v: DrawnVariant) => ({
  module: set.slug,
  actor: set.actor,
  n: v.n,
  commit: v.commit,
})

/** What the agent is told when the owner chose. */
export const chosenNote = (n: number, slug: string) =>
  `The owner chose variant ${n} of ${slug}; it is now your draft of the module. Call variants_list, then test and apply it.`
