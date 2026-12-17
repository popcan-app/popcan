import { expect, test } from "bun:test"
import { parseWidget, widgetBlockAt, widgetFaceEntryAt } from "@popcan/ui"
import type { HomeWidget, TapAnswer, TapRequest } from "../api/api.gen"
import { ApiError } from "../api/request"
import { WidgetTaps, aligned, tapID, tapRequest } from "./widget-taps"

const definition = {
  version: 1,
  id: "shop",
  title: "Shop",
  face: {
    title: "Today",
    buttons: [{ label: "Sync", action: "shop#sync" }],
    s: { rows: [{ title: "Pay", action: "open:/wallet" }] },
  },
  blocks: [
    { type: "counter", label: "Glasses", value: 4 },
    { type: "check", items: [{ id: "milk", title: "Milk" }] },
    {
      type: "choice",
      label: "Dinner",
      action: "answer",
      options: [
        { id: "a", label: "Pasta" },
        { id: "b", label: "Soup" },
      ],
    },
    { type: "prompt", label: "Note", button: "Send", to: "You", action: "answer" },
  ],
}
const parsed = parseWidget(definition)
if (!parsed.ok) throw new Error(JSON.stringify(parsed))
const kit = parsed.value

const ids = {
  "blocks.0": "count",
  "blocks.1#milk": "milk",
  "blocks.2#a": "pasta",
  "blocks.3": "note",
  "face.buttons.0": "sync",
  "face.s.rows.0": "pay",
}

const widget = (rev = 0, value = 4, updatedAt = 10): HomeWidget =>
  ({
    id: "agents.shop",
    source: "agents",
    title: "Shop",
    size: "m",
    tone: "plain",
    updatedAt,
    rev,
    definition: { ...definition, blocks: [{ ...definition.blocks[0], value }, ...definition.blocks.slice(1)] },
    taps: ids,
  }) as unknown as HomeWidget

const answer = (rev: number, value: number, more: Partial<TapAnswer> = {}): TapAnswer => ({
  outcome: "done",
  widget: { ...widget(rev, value), size: "s" },
  ...more,
})

const one = { path: "blocks.0", action: "", value: { kind: "count", delta: 1 } } as const

function server() {
  const calls: { id: string; body: TapRequest; done: (a: TapAnswer) => void; fail: (e: unknown) => void }[] = []
  const waits: number[] = []
  const taps = new WidgetTaps(
    (id, body) => new Promise((done, fail) => calls.push({ id, body, done, fail })),
    (ms) => {
      waits.push(ms)
      return Promise.resolve()
    },
  )
  return { calls, waits, taps }
}

const settle = () => new Promise((done) => setTimeout(done, 0))

const at = <T>(list: readonly T[], i: number): T => {
  const v = list[i]
  if (v === undefined) throw new Error(`nothing at ${String(i)}`)
  return v
}

test("places are named as the server names them", () => {
  for (const path of Object.keys(ids).map((k) => k.split("#")[0] ?? ""))
    expect(widgetBlockAt(kit, path) ?? widgetFaceEntryAt(kit, path)).toBeDefined()
  expect(tapID(ids, one)).toBe("count")
  expect(tapID(ids, { path: "blocks.1", action: "", value: { kind: "check", id: "milk", done: true } })).toBe("milk")
  expect(tapID(ids, { path: "face.s.rows.0", action: "open:/wallet" })).toBe("pay")
  expect(tapID({ "blocks.0#shop#a": "first" }, { path: "blocks.0", action: "shop#a" })).toBe("first")
  expect(tapID(ids, { path: "blocks.1", action: "", value: { kind: "check", id: "eggs", done: true } })).toBeUndefined()
  expect(tapID(ids, { path: "constructor", action: "" })).toBeUndefined()
  expect(tapID(undefined, one)).toBeUndefined()
})

test("a place counts only while both sides see the same blocks", () => {
  const w = widget()
  for (const path of ["blocks.0", "blocks.3", "face.buttons.0", "face.s.rows.0"])
    expect(aligned(w, kit, path)).toBe(true)
  for (const path of ["blocks.9", "face.rows.0", "constructor"]) expect(aligned(w, kit, path)).toBe(false)
  const short = { ...kit, blocks: kit.blocks.slice(1) }
  expect(aligned(w, short, "blocks.0")).toBe(false)
  expect(aligned(w, short, "face.buttons.0")).toBe(true)
})

test("a tap says what was pressed and on which version", () => {
  const w = widget()
  const body = (press: Parameters<typeof tapRequest>[1]) => tapRequest(w, press, "k")
  expect(body(one)).toEqual({ action: "count", version: 10, key: "k" })
  expect(body({ ...one, value: { kind: "count", delta: -1, undo: true } })).toMatchObject({ undo: true })
  expect(body({ path: "blocks.1", action: "", value: { kind: "check", id: "milk", done: false } })).toMatchObject({
    action: "milk",
    done: false,
  })
  expect(body({ path: "blocks.3", action: "answer", value: { kind: "prompt", text: "Hi" } })).toMatchObject({
    text: "Hi",
  })
  expect(body({ path: "face.buttons.0", action: "shop#sync", fields: { tip: 2 } })).toMatchObject({
    fields: { tip: 2 },
  })
  expect(body({ path: "face.buttons.0", action: "shop#sync", fields: {} })).toEqual({
    action: "sync",
    version: 10,
    key: "k",
  })
})

test("a tap shows at once and the server's answer replaces it", async () => {
  const { calls, taps } = server()
  const w = widget()
  const first = taps.press(w, one)
  const second = taps.press(w, one)
  expect(taps.values(w, kit)["blocks.0"]).toEqual({ count: 6, last: 1 })
  await settle()
  expect(calls).toHaveLength(1)
  expect(at(calls, 0).id).toBe("shop")
  at(calls, 0).done(answer(1, 5))
  await first
  expect(taps.shown(w).rev).toBe(1)
  expect(taps.shown(w).size).toBe("m")
  expect(taps.values(taps.shown(w), kit)["blocks.0"]?.last).toBe(1)
  await settle()
  expect(at(calls, 1).body.key).not.toBe(at(calls, 0).body.key)
  at(calls, 1).done(answer(2, 6))
  await second
  expect(taps.values(taps.shown(w), kit)).toEqual({})
  expect(taps.shown(widget(1, 5)).rev).toBe(2)
  expect(taps.shown(widget(3, 9)).rev).toBe(3)
  expect(taps.shown(widget(0, 1, 11)).updatedAt).toBe(11)
})

test("a lost answer is asked for again with the same key", async () => {
  const { calls, waits, taps } = server()
  const out = taps.press(widget(), one)
  await settle()
  at(calls, 0).fail(new TypeError("network"))
  await settle()
  at(calls, 1).fail(new ApiError(502, "bad gateway"))
  await settle()
  expect(new Set(calls.map((c) => c.body.key)).size).toBe(1)
  at(calls, 2).done(answer(1, 5, { repeated: true }))
  expect(await out).toMatchObject({ kind: "answer" })
  expect(waits).toEqual([1_000, 3_000])
})

test("a tap that was not done is taken back alone", async () => {
  const { calls, taps } = server()
  const w = widget()
  const first = taps.press(w, one)
  const tick = { path: "blocks.1", action: "", value: { kind: "check", id: "milk", done: true } } as const
  void taps.press(w, tick)
  await settle()
  at(calls, 0).fail(new ApiError(404, "gone"))
  expect(await first).toEqual({ kind: "failed" })
  expect(taps.values(w, kit)).toEqual({ "blocks.1": { done: { milk: true } } })
  const dead = server()
  const lost = dead.taps.press(w, one)
  for (let i = 0; i < 4; i++) {
    await settle()
    at(dead.calls, i).fail(new TypeError("network"))
  }
  expect(await lost).toEqual({ kind: "lost" })
  expect(dead.taps.values(w, kit)).toEqual({})
})

test("text that was not accepted goes back into its field", async () => {
  const { calls, taps } = server()
  const w = widget()
  const press = { path: "blocks.3", action: "answer", value: { kind: "prompt", text: "Back at six" } } as const
  const refused = taps.press(w, press)
  expect(taps.values(w, kit)["blocks.3"]).toEqual({ sent: true })
  await settle()
  at(calls, 0).done({ outcome: "stale", reason: "changed", widget: widget(0, 4, 12) })
  await refused
  expect(taps.values(taps.shown(w), kit)["blocks.3"]).toEqual({ text: "Back at six" })
  const sent = taps.press(taps.shown(w), press)
  await settle()
  at(calls, 1).done({ outcome: "answered", widget: widget(1, 4, 12) })
  await sent
  expect(taps.values(taps.shown(w), kit)["blocks.3"]).toEqual({ sent: true })
})

test("a widget drawn for each size names the one on the screen", async () => {
  const { calls, taps } = server()
  const w = { ...widget(), sizes: ["s", "m"] as HomeWidget["sizes"] }
  const sent = taps.press(w, one)
  await settle()
  expect(at(calls, 0).body.size).toBe("m")
  expect(tapRequest(widget(), one, "k")?.size).toBeUndefined()
  at(calls, 0).done({ outcome: "done", widget: { ...widget(1, 5), size: "m", sizes: w.sizes } })
  await sent
  expect(taps.shown(w).rev).toBe(1)
  const small = { ...w, size: "s" as const }
  expect(taps.shown(small)).toBe(small)
})

test("a press the server does not know is never sent", async () => {
  const { calls, taps } = server()
  expect(await taps.press(widget(), { path: "blocks.9", action: "shop#x" })).toEqual({ kind: "failed" })
  expect(calls).toHaveLength(0)
})

test("a code that comes after its page was left stays shut", () => {
  const { taps } = server()
  const w = widget()
  const secret = { secret: { text: "471 902" } }
  taps.set(w, "blocks.0", { opening: true })
  expect(taps.opened(w, "blocks.0", secret)).toBe(true)
  expect(taps.values(w, kit)).toEqual({ "blocks.0": secret })
  taps.set(w, "blocks.0", { opening: true })
  taps.hide()
  expect(taps.opened(w, "blocks.0", secret)).toBe(false)
  expect(taps.values(w, kit)).toEqual({})
  const later = widget(0, 4, 11)
  taps.set(w, "blocks.0", { opening: true })
  taps.set(later, "blocks.3", { text: "kept" })
  expect(taps.opened(w, "blocks.0", secret)).toBe(false)
  expect(taps.values(later, kit)).toEqual({ "blocks.3": { text: "kept" } })
})

test("an opened code closes and leaves the rest", () => {
  const { taps } = server()
  const w = widget()
  taps.set(w, "blocks.0", { secret: { text: "471 902" } })
  taps.set(w, "blocks.3", { text: "kept" })
  let calls = 0
  taps.subscribe(() => calls++)
  taps.hide()
  taps.hide()
  expect(taps.values(w, kit)).toEqual({ "blocks.3": { text: "kept" } })
  expect(calls).toBe(1)
})
