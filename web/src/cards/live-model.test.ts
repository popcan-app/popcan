import { expect, test } from "bun:test"
import { parseWidget, type WidgetDefinition } from "@popcan/ui"
import {
  cardPress,
  LIVE_FOR_MS,
  LIVE_MS,
  pressThrough,
  readAfterPress,
  readLivePage,
  readLiveWidget,
  readPageAnswer,
  readTapAnswer,
  watchLive,
  widgetTapBody,
  type LiveWidget,
} from "./live-model"
import { page, widget } from "./live-testkit"
import { mutate } from "./testkit"

const sha = "c".repeat(64)
const png = "data:image/png;base64,iVBORw0KGgo="

test("a widget card reads only what it can draw", () => {
  const w = readLiveWidget(widget(), { [sha]: png })
  expect(w?.id).toBe("groceries")
  expect(w?.size).toBe("m")
  expect(w?.taps).toEqual({ "blocks.1": "abcdefghijklmnop", "blocks.1#milk": "bcdefghijklmnopq" })
  expect(w?.imagesLeftOut).toBe(false)
  expect(JSON.stringify(w?.widget)).toContain(png)
  expect(readLiveWidget(widget(), {})?.imagesLeftOut).toBe(true)
  expect(JSON.stringify(readLiveWidget(widget())?.widget)).toContain(`/media/${sha}`)
  for (const bad of [undefined, "x", widget({ id: "../x" }), widget({ size: "w" }), widget({ tree: { title: 5 } })])
    expect(readLiveWidget(bad, {})).toBeUndefined()
})

test("a press says what the owner did, and only at a place the server named", () => {
  const w = readLiveWidget(widget(), {}) as LiveWidget
  expect(widgetTapBody(w, { path: "blocks.1", action: "shop#order" }, "k".repeat(16))).toEqual({
    action: "abcdefghijklmnop",
    version: 1_800_000_000_000,
    key: "k".repeat(16),
    size: "m",
  })
  const check = widgetTapBody(
    w,
    { path: "blocks.1", action: "x", value: { kind: "check", id: "milk", done: true } },
    "k",
  )
  expect(check?.action).toBe("bcdefghijklmnopq")
  expect(check?.done).toBe(true)
  expect(
    widgetTapBody(w, { path: "blocks.1", action: "x", value: { kind: "count", delta: -1, undo: true } }, "k")?.undo,
  ).toBe(true)
  expect(widgetTapBody(w, { path: "blocks.1", action: "x", value: { kind: "prompt", text: "Milk" } }, "k")?.text).toBe(
    "Milk",
  )
  expect(widgetTapBody(w, { path: "blocks.0", action: "x" }, "k")).toBeUndefined()
})

test("answers of presses are read by their known words", () => {
  expect(readTapAnswer({ outcome: "open", open: "https://phone.example/pages/a/b", inbox: "x y" })).toEqual({
    outcome: "open",
    open: "https://phone.example/pages/a/b",
    reason: undefined,
    inbox: undefined,
    run: undefined,
  })
  expect(readTapAnswer({ outcome: "paid" })).toBeUndefined()
  expect(readTapAnswer({ outcome: "refused", reason: "nope" })?.reason).toBeUndefined()
  expect(readPageAnswer({ outcome: "refused", reason: "no_code" })?.reason).toBe("no_code")
  expect(readPageAnswer({ outcome: "answered" })).toBeUndefined()
})

test("a widget deep in a page's tabs keeps its values and pictures in a host", () => {
  const spend = {
    version: 1,
    id: "spend",
    title: "Spend",
    size: "m",
    blocks: [
      { type: "image", src: `/media/${sha}`, alt: "shop" },
      {
        type: "chart",
        kind: "stacked-bar",
        label: "Spend",
        labels: ["Mon", "Tue", "Wed"],
        series: [{ id: "food", label: "Food", values: [1, 2, 3] }],
      },
    ],
  }
  const inner = { type: "tabs", tabs: [{ label: "In", blocks: [{ type: "widget", widget: spend }] }] }
  const deep = page(
    {},
    { page: { title: "Deep", blocks: [{ type: "tabs", tabs: [{ label: "Out", blocks: [inner] }] }] } },
  )
  for (const images of [{}, { [sha]: png }]) {
    const p = readLivePage(deep, images)
    const w: unknown = p?.blocks[0]?.tabs?.[0]?.blocks[0]?.tabs?.[0]?.blocks[0]?.widget
    const blocks = (w as { blocks?: { series?: { values?: number[] }[] }[] } | undefined)?.blocks
    expect(blocks?.[1]?.series?.[0]?.values).toEqual([1, 2, 3])
    const image: unknown = blocks?.[0]
    const want: unknown = Object.hasOwn(images, sha)
      ? { type: "image", src: png, alt: "shop" }
      : { type: "image", alt: "shop" }
    expect(image).toEqual(want)
    expect(p?.imagesLeftOut).toBe(!Object.hasOwn(images, sha))
  }
})

test("a page card reads its blocks, presses and state", () => {
  const p = readLivePage(page(), { [sha]: png })
  expect(p?.skill).toBe("docs")
  expect(p?.params).toBe("mode=qr")
  expect(p?.drawn).toBe(true)
  expect(p?.blocks.map((b) => b.type)).toEqual(["text", "image", "button", "tabs"])
  expect(p?.blocks[3]?.tabs?.[0]?.blocks.map((b) => b.type)).toEqual(["heading"])
  expect(p?.blocks[1]?.src).toBe(png)
  expect(Object.keys(p?.pressed ?? {})).toEqual(["abcdefghijklmnop"])
  expect(readLivePage(page(), {})?.imagesLeftOut).toBe(true)
  const never = readLivePage(page({}, { page: undefined, waiting: true }))
  expect(never?.drawn).toBe(false)
  expect(never?.waiting).toBe(true)
  for (const bad of [undefined, { page: "x" }, page({}, { skill: "../x" }), page({}, { name: "" })])
    expect(readLivePage(bad)).toBeUndefined()
})

test("no data breaks the readers", () => {
  for (const v of mutate(widget(), 300)) readLiveWidget(v, { [sha]: png })
  for (const v of mutate(page(), 300)) readLivePage(v, { [sha]: png })
  for (const v of mutate({ outcome: "done", reason: "busy", open: "/x" }, 100)) {
    readTapAnswer(v)
    readPageAnswer(v)
  }
})

function clock() {
  let now = 0
  const timers: { at: number; f: () => void }[] = []
  return {
    now: () => now,
    after: (ms: number, f: () => void) => {
      const t = { at: now + ms, f }
      timers.push(t)
      return () => timers.splice(timers.indexOf(t), 1)
    },
    async run(ms: number) {
      const until = now + ms
      for (;;) {
        timers.sort((a, b) => a.at - b.at)
        const next = timers[0]
        if (!next || next.at > until) break
        timers.shift()
        now = next.at
        next.f()
        await Promise.resolve()
        await Promise.resolve()
      }
      now = until
    },
    pending: () => timers.length,
  }
}

test("a live card reads again every 15 s while it is seen, for half an hour", async () => {
  const c = clock()
  let reads = 0
  let hidden = false
  let stopped = false
  const views: number[] = []
  const stop = watchLive({
    read: async () => ++reads,
    after: c.after,
    hidden: () => hidden,
    now: c.now,
    onView: (v) => views.push(v),
    onStop: () => (stopped = true),
  })
  await c.run(LIVE_MS - 1)
  expect(reads).toBe(0)
  await c.run(1)
  expect(views).toEqual([1])
  hidden = true
  await c.run(LIVE_MS * 4)
  expect(reads).toBe(1)
  hidden = false
  await c.run(LIVE_FOR_MS)
  expect(stopped).toBe(true)
  expect(c.pending()).toBe(0)
  stop()
})

test("a card hidden past its half hour stops without one more read", async () => {
  const c = clock()
  let reads = 0
  let hidden = true
  let stopped = false
  watchLive({
    read: async () => ++reads,
    after: c.after,
    hidden: () => hidden,
    now: c.now,
    onView: () => undefined,
    onStop: () => (stopped = true),
  })
  await c.run(LIVE_FOR_MS + LIVE_MS)
  expect(stopped).toBe(true)
  expect(c.pending()).toBe(0)
  hidden = false
  await c.run(LIVE_MS * 4)
  expect(reads).toBe(0)
})

test("a live card stops after three failed reads, or when it goes away", async () => {
  const c = clock()
  let reads = 0
  let stopped = false
  watchLive({
    read: async () => {
      reads++
      throw new Error("down")
    },
    after: c.after,
    hidden: () => false,
    now: c.now,
    onView: () => undefined,
    onStop: () => (stopped = true),
  })
  await c.run(LIVE_MS * 10)
  expect(reads).toBe(3)
  expect(stopped).toBe(true)

  const d = clock()
  let more = 0
  const stop = watchLive({
    read: async () => ++more,
    after: d.after,
    hidden: () => false,
    now: d.now,
    onView: () => undefined,
    onStop: () => undefined,
  })
  await d.run(LIVE_MS)
  stop()
  await d.run(LIVE_MS * 5)
  expect(more).toBe(1)
  expect(d.pending()).toBe(0)
})

test("a press through a card's tool is failed when the tool refuses or answers nonsense", async () => {
  const asked: unknown[] = []
  const ok = await pressThrough(
    async (tool, args) => {
      asked.push([tool, args])
      return { text: "", data: { outcome: "done" } }
    },
    "widget_tap",
    { id: "w" },
    readTapAnswer,
  )
  expect(ok).toEqual({ kind: "answer", answer: { outcome: "done" } as never })
  expect(asked).toEqual([["widget_tap", { id: "w" }]])
  const refused = await pressThrough(() => Promise.reject(new Error("only the owner")), "widget_tap", {}, readTapAnswer)
  expect(refused.kind).toBe("failed")
  const odd = await pressThrough(async () => ({ text: "", data: { outcome: "won" } }), "page_press", {}, readPageAnswer)
  expect(odd.kind).toBe("failed")
})

test("a widget button that takes fields is only usable in Popcan, and says so", () => {
  const tree = {
    version: 1,
    id: "card",
    title: "Card",
    size: "m",
    blocks: [
      { type: "button", label: "Top up", action: "card#topup", fields: [{ kind: "number", name: "n", label: "N" }] },
      { type: "button", label: "Claim", action: "card#claim" },
    ],
  }
  const parsed = parseWidget(tree)
  if (!parsed.ok) throw new Error("the widget does not parse")
  const kit: WidgetDefinition = parsed.value
  const taps = { "blocks.0": "abcdefghijklmnop", "blocks.1": "bcdefghijklmnopq" }
  expect(cardPress(kit, tree, taps, { path: "blocks.0", action: "card#topup" })).toEqual({
    kind: "panel",
    label: "Top up",
  })
  expect(cardPress(kit, tree, {}, { path: "blocks.0", action: "card#topup" })).toEqual({
    kind: "panel",
    label: "Top up",
  })
  expect(cardPress(kit, tree, taps, { path: "blocks.1", action: "card#claim" })).toEqual({
    kind: "send",
    tap: "bcdefghijklmnopq",
    label: "Claim",
  })
  expect(cardPress(kit, tree, {}, { path: "blocks.1", action: "card#claim" })).toBeUndefined()
  expect(cardPress(kit, { ...tree, blocks: [] }, taps, { path: "blocks.1", action: "card#claim" })).toBeUndefined()
})

test("a press that only changed a kept value is read once more, when it is drawn", async () => {
  const seen: number[] = []
  const timers: [number, () => void][] = []
  let n = 0
  const go = (answer: { outcome: string; run?: string }) =>
    readAfterPress(
      async () => ++n,
      { kind: "answer", answer },
      (v) => seen.push(v),
      (ms, f) => timers.push([ms, f]),
    )
  await go({ outcome: "done" })
  expect([seen, timers.length]).toEqual([[1], 1])
  timers[0]?.[1]()
  await Promise.resolve()
  await Promise.resolve()
  expect(seen).toEqual([1, 2])
  await go({ outcome: "done", run: "run_x" })
  await go({ outcome: "started" })
  expect(timers.length).toBe(1)
})
