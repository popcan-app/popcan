import { expect, test } from "bun:test"
import {
  LIVE_FOR_MS,
  LIVE_MS,
  pressThrough,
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
