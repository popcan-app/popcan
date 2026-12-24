import { parseWidget, type SortState, type WidgetDefinition as KitWidget } from "@popcan/ui"
import type { PageAnswer, PageBlock, PageInfo, RowOrder, TableColumn } from "../api/api.gen"
import { t } from "../i18n"
import { dateTime, shortDate } from "../lib/format"
import type { Delivered } from "../lib/widget-taps"
import { tapNotice, type TapNotice } from "./home-model"

/** The most rows one button or question takes. */
export const MAX_PICKED = 50
export const MAX_QUESTION = 2000

export interface Picked {
  /** The key as text, to tell the rows apart. */
  id: string
  key: unknown
}

/** The picked rows of every table and grid of a page. */
export type Picks = Readonly<Record<string, readonly Picked[]>>

export const keyId = (key: unknown): string => JSON.stringify(key) ?? ""

/** The rows picked after a change of the boxes. Those on other pages of the table stay, and nothing over the cap. */
export function repick(old: readonly Picked[], ids: readonly string[], shown: readonly Picked[]): Picked[] {
  const want = new Set(ids)
  const kept = old.filter((p) => want.has(p.id))
  const have = new Set(kept.map((p) => p.id))
  return [...kept, ...shown.filter((p) => want.has(p.id) && !have.has(p.id))].slice(0, MAX_PICKED)
}

function everyBlock(blocks: readonly PageBlock[]): PageBlock[] {
  return blocks.flatMap((b) => [b, ...(b.tabs ?? []).flatMap((tab) => everyBlock(tab.blocks))])
}

/** The picks that the page still has a place for: a grid's cards may be gone, a table's rows only the server knows. */
export function livePicks(picks: Picks, blocks: readonly PageBlock[]): Picks {
  const out: Record<string, readonly Picked[]> = {}
  for (const b of everyBlock(blocks)) {
    const mine = b.id && b.select ? picks[b.id] : undefined
    if (!b.id || !mine) continue
    const items = b.type === "grid" ? new Set((b.items ?? []).map((i) => i.id)) : undefined
    out[b.id] = items ? mine.filter((p) => typeof p.key === "string" && items.has(p.key)) : mine
  }
  return out
}

export type Part =
  | { kind: "block"; key: string; block: PageBlock }
  | { kind: "widgets"; key: string; blocks: PageBlock[] }

/** The blocks in order; widgets that follow each other share a grid, as on the home page. */
export function partsOf(blocks: readonly PageBlock[]): Part[] {
  const out: Part[] = []
  for (const [i, block] of blocks.entries()) {
    const key = `${i}-${block.type}`
    const last = out.at(-1)
    if (block.type !== "widget") out.push({ kind: "block", key, block })
    else if (last?.kind === "widgets") last.blocks.push(block)
    else out.push({ kind: "widgets", key, blocks: [block] })
  }
  return out
}

export function widgetIn(block: PageBlock): KitWidget | undefined {
  if (!block.widget) return undefined
  const parsed = parseWidget(block.widget)
  return parsed.ok ? parsed.value : undefined
}

/** The labels as names that differ: a second one gets a number. */
export function namesOf(labels: readonly string[]): string[] {
  const seen = new Map<string, number>()
  return labels.map((label) => {
    const n = (seen.get(label) ?? 0) + 1
    seen.set(label, n)
    return `${n}:${label}`
  })
}

const pictureRe = /^\/media\/[a-f0-9]{64}$/

/** A picture is only ever one this server keeps. */
export const pictureOf = (src: string | undefined): string | undefined =>
  src !== undefined && pictureRe.test(src) ? src : undefined

export function cellText(kind: TableColumn["kind"], value: unknown): string {
  if (value === null || value === undefined) return "—"
  if (kind === "bool") return t(value === true || value === 1 ? "views.table.yes" : "views.table.no")
  if (typeof value === "number") {
    if (kind === "date") return shortDate(value)
    if (kind === "time") return dateTime(value)
    return kind === "number" ? value.toLocaleString(undefined, { maximumFractionDigits: 6 }) : String(value)
  }
  return typeof value === "string" ? value : JSON.stringify(value)
}

export const orderOf = (sort: SortState | null): RowOrder | undefined =>
  sort ? { column: sort.column, desc: sort.direction === "desc" } : undefined

export const pagePath = (p: Pick<PageInfo, "skill" | "name">): string =>
  `/pages/${encodeURIComponent(p.skill)}/${encodeURIComponent(p.name)}`

/** What the owner is told about a press or a question on a page. */
export function pageNotice(out: Delivered<PageAnswer>, name: string): TapNotice | undefined {
  if (out.kind !== "answer") return tapNotice(out, name, false)
  const { outcome, reason, inbox, run } = out.answer
  if (outcome === "stale" || reason === "changed") return { ok: false, text: t("pages.press.stale", { name }) }
  if (outcome === "asked" || (outcome === "done" && !run)) return undefined
  if (reason === "agent") return { ok: false, text: t("pages.press.agent") }
  if (reason === "picture") return { ok: false, text: t("pages.capture.picture") }
  if (reason === "no_code") return { ok: false, text: t("pages.capture.noCode") }
  if (outcome === "done") return { ok: true, text: t("pages.press.done", { name }) }
  return tapNotice({ kind: "answer", answer: { outcome, reason, inbox } }, name, false)
}

/** Whether the picked rows went along with what was pressed, so that they can be let go. */
export const took = (out: Delivered<PageAnswer>): boolean =>
  out.kind === "answer" && ["done", "started", "confirm", "asked"].includes(out.answer.outcome)
