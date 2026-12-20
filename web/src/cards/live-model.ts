import { parseWidget, type FaceTapValue, type WidgetDefinition } from "@popcan/ui"
import type { PageAnswer, PageBlock, PageItem, PagePressed, TapAnswer, TapRequest } from "../api/api.gen"
import { tapID, type Press } from "../lib/widget-taps"
import type { Delivered } from "../lib/widget-taps"
import { clip, isRecord, whole, type CardProps } from "./card-props"
import { withImages } from "./preview-model"

export const WIDGET_READ = "widget_show"
export const WIDGET_TAP = "widget_tap"
export const PAGE_READ = "page_show"
export const PAGE_PRESS = "page_press"

const SIZES = ["s", "m", "l"] as const
export type LiveSize = (typeof SIZES)[number]

const MAX_TITLE = 200
const MAX_LINK = 2048
const MAX_TAPS = 256
const MAX_BLOCKS = 200
const MAX_REASON = 600
const tapRe = /^[a-z2-7]{16}$/
const slugRe = /^[a-z0-9][a-z0-9-]{0,47}$/

export interface LiveWidget {
  id: string
  title: string
  size: LiveSize
  version: number
  widget: WidgetDefinition
  /** The tree as the server sent it, to tell whether a place means the same to both. */
  tree: unknown
  taps: Readonly<Record<string, string>>
  canPress: boolean
  link: string
  readAt: number
  imagesLeftOut: boolean
}

function readTaps(raw: unknown): Record<string, string> {
  if (!isRecord(raw)) return {}
  const out: Record<string, string> = {}
  for (const [place, id] of Object.entries(raw).slice(0, MAX_TAPS))
    if (typeof id === "string" && tapRe.test(id) && place.length <= 200) out[place] = id
  return out
}

/** Reads a widget_show result; images is undefined in the panel, which loads /media/ itself. */
export function readLiveWidget(data: unknown, images?: Readonly<Record<string, string>>): LiveWidget | undefined {
  if (!isRecord(data) || typeof data.id !== "string" || !slugRe.test(data.id)) return undefined
  const size = SIZES.find((s) => s === data.size)
  const left = { out: false }
  const tree = images ? withImages(data.tree, images, left) : data.tree
  const parsed = parseWidget(tree)
  if (!size || !parsed.ok) return undefined
  return {
    id: data.id,
    title: clip(data.title, MAX_TITLE) || parsed.value.title,
    size,
    version: whole(data.version),
    widget: { ...parsed.value, size },
    tree,
    taps: readTaps(data.taps),
    canPress: data.canPress === true,
    link: clip(data.link, MAX_LINK),
    readAt: whole(data.readAt),
    imagesLeftOut: left.out,
  }
}

/** What the server is sent for a press on a widget, or undefined when the place is not one it can be pressed at. */
export function widgetTapBody(w: LiveWidget, press: Press, key: string): TapRequest | undefined {
  const action = tapID(w.taps, press)
  if (!action) return undefined
  const body: TapRequest = { action, version: w.version, key, size: w.size }
  const value: FaceTapValue | undefined = press.value
  if (value?.kind === "check") body.done = value.done
  if (value?.kind === "count" && value.undo) body.undo = true
  if (value?.kind === "prompt") body.text = value.text
  return body
}

const TAP_OUTCOMES = ["done", "started", "confirm", "answered", "open", "stale", "refused"] as const
const TAP_REASONS = [
  "changed",
  "input",
  "nothing_to_undo",
  "limit",
  "not_approved",
  "paused",
  "busy",
  "gone",
  "failed",
  "lost",
  "denied",
] as const
const PAGE_OUTCOMES = ["done", "started", "confirm", "open", "asked", "stale", "refused"] as const
const PAGE_REASONS = [
  "changed",
  "input",
  "limit",
  "not_approved",
  "paused",
  "busy",
  "gone",
  "failed",
  "lost",
  "denied",
  "agent",
  "picture",
  "no_code",
] as const

const idOf = (v: unknown) => (typeof v === "string" && /^[A-Za-z0-9_-]{1,64}$/.test(v) ? v : undefined)

/** What a press on a widget did, as widget_tap answers it. */
export function readTapAnswer(raw: unknown): TapAnswer | undefined {
  if (!isRecord(raw)) return undefined
  const outcome = TAP_OUTCOMES.find((o) => o === raw.outcome)
  if (!outcome) return undefined
  return {
    outcome,
    reason: TAP_REASONS.find((r) => r === raw.reason),
    inbox: idOf(raw.inbox),
    run: idOf(raw.run),
    open: clip(raw.open, MAX_LINK) || undefined,
  }
}

/** What a press on a page did, as page_press answers it. */
export function readPageAnswer(raw: unknown): PageAnswer | undefined {
  if (!isRecord(raw)) return undefined
  const outcome = PAGE_OUTCOMES.find((o) => o === raw.outcome)
  if (!outcome) return undefined
  return {
    outcome,
    reason: PAGE_REASONS.find((r) => r === raw.reason),
    inbox: idOf(raw.inbox),
    run: idOf(raw.run),
    open: clip(raw.open, MAX_LINK) || undefined,
  }
}

export interface LivePage {
  skill: string
  name: string
  params: string
  title: string
  description: string
  error: string
  paused: boolean
  waiting: boolean
  drawn: boolean
  blocks: PageBlock[]
  pressed: Readonly<Record<string, PagePressed>>
  canPress: boolean
  link: string
  readAt: number
  imagesLeftOut: boolean
}

const PRESSED = ["done", "started", "waiting", "denied", "failed", "lost"] as const

function readPressed(raw: unknown): Record<string, PagePressed> {
  if (!isRecord(raw)) return {}
  const out: Record<string, PagePressed> = {}
  for (const [tap, v] of Object.entries(raw).slice(0, MAX_TAPS)) {
    const status = isRecord(v) ? PRESSED.find((s) => s === v.status) : undefined
    if (tapRe.test(tap) && isRecord(v) && status) out[tap] = { status, at: whole(v.at), inbox: idOf(v.inbox) }
  }
  return out
}

const MAX_TEXT = 20_000
const MAX_ITEMS = 200
const MAX_TABS = 12

const text = (v: unknown, max = MAX_TITLE) => clip(v, max) || undefined
const tapOf = (v: unknown) => (typeof v === "string" && tapRe.test(v) ? v : undefined)

function readItem(v: unknown): PageItem | undefined {
  if (!isRecord(v) || typeof v.id !== "string" || typeof v.title !== "string") return undefined
  const button = isRecord(v.button)
    ? { label: clip(v.button.label, MAX_TITLE), tap: tapOf(v.button.tap), action: "" }
    : undefined
  return {
    id: clip(v.id, MAX_TITLE),
    title: clip(v.title, MAX_TITLE),
    detail: text(v.detail, MAX_REASON),
    value: text(v.value),
    tag: text(v.tag),
    image: text(v.image, MAX_TEXT),
    button,
  }
}

/** The blocks of a page with only the members the card draws, each of the type it draws. */
function readBlocks(raw: unknown, depth = 0): PageBlock[] {
  if (!Array.isArray(raw) || depth > 2) return []
  const out: PageBlock[] = []
  for (const b of (raw as unknown[]).slice(0, MAX_BLOCKS)) {
    if (!isRecord(b) || typeof b.type !== "string") continue
    out.push({
      type: b.type as PageBlock["type"],
      text: text(b.text, MAX_TEXT),
      level: b.level === 3 ? 3 : undefined,
      title: text(b.title),
      empty: text(b.empty),
      label: text(b.label),
      src: text(b.src, MAX_TEXT),
      alt: text(b.alt),
      caption: text(b.caption, MAX_REASON),
      variant: text(b.variant) as PageBlock["variant"],
      from: text(b.from),
      tap: tapOf(b.tap),
      fields: Array.isArray(b.fields) && b.fields.length > 0 ? (b.fields as PageBlock["fields"]) : undefined,
      items: Array.isArray(b.items)
        ? (b.items as unknown[])
            .slice(0, MAX_ITEMS)
            .map(readItem)
            .filter((i) => i !== undefined)
        : undefined,
      widget: isRecord(b.widget) ? (b.widget as PageBlock["widget"]) : undefined,
      taps: isRecord(b.taps) ? readTaps(b.taps) : undefined,
      tabs: Array.isArray(b.tabs)
        ? (b.tabs as unknown[])
            .slice(0, MAX_TABS)
            .filter(isRecord)
            .map((tab) => ({ label: clip(tab.label, MAX_TITLE), blocks: readBlocks(tab.blocks, depth + 1) }))
        : undefined,
    })
  }
  return out
}

/** Reads a page_show result; images is undefined in the panel. */
export function readLivePage(data: unknown, images?: Readonly<Record<string, string>>): LivePage | undefined {
  if (!isRecord(data) || !isRecord(data.page)) return undefined
  const p = data.page
  if (typeof p.skill !== "string" || !slugRe.test(p.skill) || typeof p.name !== "string" || !p.name) return undefined
  const left = { out: false }
  const drawn = isRecord(p.page) ? (images ? withImages(p.page, images, left) : p.page) : undefined
  const page = isRecord(drawn) ? drawn : undefined
  return {
    skill: p.skill,
    name: clip(p.name, 64),
    params: clip(p.params, 1024),
    title: clip(p.title, MAX_TITLE) || clip(page?.title, MAX_TITLE) || p.name,
    description: clip(p.description, MAX_REASON),
    error: clip(p.error, MAX_REASON),
    paused: p.paused === true,
    waiting: p.waiting === true,
    drawn: page !== undefined,
    blocks: readBlocks(page?.blocks),
    pressed: readPressed(p.pressed),
    canPress: data.canPress === true,
    link: clip(data.link, MAX_LINK),
    readAt: whole(data.readAt),
    imagesLeftOut: left.out,
  }
}

export interface LiveWatch<V> {
  read: () => Promise<V | undefined>
  after: (ms: number, f: () => void) => () => void
  hidden: () => boolean
  now: () => number
  onView: (v: V) => void
  /** The card stopped reading: half an hour went by, or three reads failed. */
  onStop: () => void
}

export const LIVE_MS = 15_000
export const LIVE_FOR_MS = 30 * 60_000
const TRIES = 3
const HIDDEN_MS = 1000

/** Reads a live card again every 15 s while it can be seen, for half an hour, until three reads in a row fail. */
export function watchLive<V>(w: LiveWatch<V>): () => void {
  const started = w.now()
  let failed = 0
  let cancel: (() => void) | undefined
  let closed = false
  const later = (ms: number) => {
    cancel = w.after(ms, check)
  }
  const next = () => {
    if (closed) return
    if (failed >= TRIES || w.now() - started >= LIVE_FOR_MS) w.onStop()
    else later(LIVE_MS)
  }
  const check = () => {
    cancel = undefined
    if (w.hidden()) {
      later(HIDDEN_MS)
      return
    }
    w.read().then(
      (v) => {
        if (closed) return
        if (v) {
          failed = 0
          w.onView(v)
        } else failed += 1
        next()
      },
      () => {
        failed += 1
        next()
      },
    )
  }
  later(LIVE_MS)
  return () => {
    closed = true
    cancel?.()
  }
}

/** A press through a tool the card may call. A refused call is a failed press; the card never retries it. */
export async function pressThrough<A>(
  call: NonNullable<CardProps["call"]>,
  tool: string,
  args: Record<string, unknown>,
  read: (raw: unknown) => A | undefined,
): Promise<Delivered<A>> {
  try {
    const answer = read((await call(tool, args)).data)
    return answer ? { kind: "answer", answer } : { kind: "failed" }
  } catch {
    return { kind: "failed" }
  }
}
