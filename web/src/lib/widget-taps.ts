import { nextFaceValue, widgetBlockAt, type FaceTapValue, type FaceValues, type WidgetDefinition } from "@popcan/ui"
import type { HomeWidget, TapAnswer, TapRequest } from "../api/api.gen"
import { ApiError } from "../api/request"
import { concealed, tapsOf, withValue, type Taps } from "./widget-face"

/** How long an opened code or text stays on the screen. */
export const REVEAL_MS = 60_000
const RETRIES = [1_000, 3_000, 8_000]

export interface Press {
  path: string
  action: string
  value?: FaceTapValue
  fields?: Record<string, unknown>
}

export type Delivered<A> = { kind: "answer"; answer: A } | { kind: "lost" } | { kind: "failed" }
export type TapOutcome = Delivered<TapAnswer>

type Send = (widget: string, body: TapRequest) => Promise<TapAnswer>

interface Pending {
  path: string
  value?: FaceTapValue
}

function inside(node: unknown, key: string): unknown {
  return typeof node === "object" && node !== null && Object.hasOwn(node, key)
    ? (node as Record<string, unknown>)[key]
    : undefined
}

/** Whether a path means the same thing to the server and to the kit, which leaves out what it cannot read. */
export function aligned(w: Pick<HomeWidget, "definition">, kit: WidgetDefinition, path: string): boolean {
  let ours: unknown = w.definition
  let drawn: unknown = kit
  for (const key of path.split(".")) {
    if (Array.isArray(ours) && (!Array.isArray(drawn) || ours.length !== drawn.length)) return false
    ours = inside(ours, key)
    drawn = inside(drawn, key)
  }
  return ours !== undefined && drawn !== undefined
}

/** The id the server gave to what is under a path, such as blocks.0 or face.buttons.1. */
export function tapID(taps: HomeWidget["taps"], { path, action, value }: Press): string | undefined {
  if (!taps) return undefined
  const key = value && "id" in value ? `${path}#${value.id}` : Object.hasOwn(taps, path) ? path : `${path}#${action}`
  return Object.hasOwn(taps, key) ? taps[key] : undefined
}

export function tapRequest(w: HomeWidget, press: Press, key: string): TapRequest | undefined {
  const action = tapID(w.taps, press)
  if (!action) return undefined
  const body: TapRequest = { action, version: w.updatedAt ?? 0, key }
  const { value, fields } = press
  if (w.sizes?.length) body.size = w.size
  if (value?.kind === "check") body.done = value.done
  if (value?.kind === "count" && value.undo) body.undo = true
  if (value?.kind === "prompt") body.text = value.text
  if (fields && Object.keys(fields).length > 0) body.fields = fields
  return body
}

// randomUUID is missing on a page opened over plain http.
export const newKey = () =>
  Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, "0")).join("")

const newer = (a: HomeWidget, b: HomeWidget) => (a.updatedAt ?? 0) - (b.updatedAt ?? 0) || (a.rev ?? 0) - (b.rev ?? 0)

const pause = (ms: number) => new Promise<void>((done) => setTimeout(done, ms))

/** Sends the same press again while the server does not answer. Its key keeps it from being done twice. */
export async function deliver<A>(send: () => Promise<A>, wait = pause): Promise<Delivered<A>> {
  for (let i = 0; ; i++) {
    try {
      return { kind: "answer", answer: await send() }
    } catch (err) {
      if (err instanceof ApiError && err.status < 500 && err.status !== 429) return { kind: "failed" }
      const ms = RETRIES[i]
      if (ms === undefined) return { kind: "lost" }
      await wait(ms)
    }
  }
}

/**
 * Taps on their way to the server. A card shows them at once over the newest widget known, and they are gone from it when
 * the server has answered, so what stays on the screen is always the server's.
 */
export class WidgetTaps {
  readonly #send: Send
  readonly #wait: (ms: number) => Promise<void>
  readonly #pending = new Map<string, Pending[]>()
  readonly #newest = new Map<string, HomeWidget>()
  readonly #last = new Map<string, Promise<unknown>>()
  readonly #listeners = new Set<() => void>()
  #own: Taps = {}
  #version = 0

  constructor(send: Send, wait = pause) {
    this.#send = send
    this.#wait = wait
  }

  readonly subscribe = (f: () => void) => {
    this.#listeners.add(f)
    return () => this.#listeners.delete(f)
  }

  readonly version = () => this.#version

  #changed() {
    this.#version++
    for (const f of this.#listeners) f()
  }

  /** The newest widget known: a list asked for before a tap may come after its answer. */
  shown(w: HomeWidget): HomeWidget {
    const known = this.#newest.get(w.id)
    if (!known || newer(known, w) <= 0) return w
    if (w.sizes?.length && known.size !== w.size) return w
    const { title, icon, accent, by, skill, body, definition, failing, paused, taps, updatedAt, rev } = known
    return { ...w, title, icon, accent, by, skill, body, definition, failing, paused, taps, updatedAt, rev }
  }

  values(w: HomeWidget, kit: WidgetDefinition): FaceValues {
    let taps: Taps = { [w.id]: { at: 0, values: tapsOf(this.#own, w.id, w.updatedAt ?? 0) } }
    for (const { path, value } of this.#pending.get(w.id) ?? []) {
      const block = widgetBlockAt(kit, path)
      if (value && block && isFaceBlock(block))
        taps = withValue(taps, w.id, 0, path, nextFaceValue(block, tapsOf(taps, w.id, 0)[path], value))
    }
    return tapsOf(taps, w.id, 0)
  }

  async press(w: HomeWidget, press: Press): Promise<TapOutcome> {
    const body = tapRequest(w, press, newKey())
    if (!body) return { kind: "failed" }
    const mine: Pending = { path: press.path, value: press.value }
    this.#pending.set(w.id, [...(this.#pending.get(w.id) ?? []), mine])
    this.#changed()
    const before = this.#last.get(w.id) ?? Promise.resolve()
    const now = before.then(() => deliver(() => this.#send(w.id.slice(w.source.length + 1), body), this.#wait))
    this.#last.set(w.id, now)
    const out = await now
    if (this.#last.get(w.id) === now) this.#last.delete(w.id)
    const left = (this.#pending.get(w.id) ?? []).filter((p) => p !== mine)
    if (left.length > 0) this.#pending.set(w.id, left)
    else this.#pending.delete(w.id)
    const fresh = out.kind === "answer" ? out.answer.widget : undefined
    if (fresh && newer(fresh, this.#newest.get(w.id) ?? w) >= 0) this.#newest.set(w.id, fresh)
    const { value } = press
    if (value?.kind === "prompt") {
      const sent = out.kind === "answer" && !["refused", "stale"].includes(out.answer.outcome)
      const at = this.shown(w).updatedAt ?? 0
      this.#own = withValue(this.#own, w.id, at, press.path, sent ? { sent: true } : { text: value.text })
    }
    this.#changed()
    return out
  }

  set(w: HomeWidget, path: string, value: FaceValues[string] | undefined) {
    this.#own = withValue(this.#own, w.id, w.updatedAt ?? 0, path, value)
    this.#changed()
  }

  /** Shows what a reveal brought, unless it was closed or the widget was saved again meanwhile. */
  opened(w: HomeWidget, path: string, value: FaceValues[string]): boolean {
    if (!tapsOf(this.#own, w.id, w.updatedAt ?? 0)[path]?.opening) return false
    this.set(w, path, value)
    return true
  }

  /** Takes what a tap opened off the screen; with a path only that one. */
  hide(id?: string, path?: string) {
    const next = concealed(this.#own, id, path)
    if (next === this.#own) return
    this.#own = next
    this.#changed()
  }
}

function isFaceBlock(
  block: NonNullable<ReturnType<typeof widgetBlockAt>>,
): block is Extract<typeof block, { type: "check" | "counter" | "choice" | "prompt" }> {
  return ["check", "counter", "choice", "prompt"].includes(block.type)
}
