import { expect, test } from "bun:test"
import { parseWidget } from "@popcan/ui"
import { blockIndex, concealed, hasTimer, readSecret, tapped, tapsOf, withValue, type Taps } from "./widget-face"

const parsed = parseWidget({
  version: 1,
  id: "w",
  title: "W",
  face: {},
  blocks: [
    { type: "counter", label: "Glasses", value: 4, action: "water#drink" },
    { type: "check", action: "shop#tick", items: [{ id: "milk", title: "Milk" }] },
    { type: "timer", label: "Tea", ends: 1_800_000_000_000 },
  ],
})
if (!parsed.ok) throw new Error("not read")
const widget = parsed.value

test("taps are kept until the widget is saved again", () => {
  let taps: Taps = {}
  taps = tapped(taps, "w", 10, widget, "blocks.0", { kind: "count", delta: 1 })
  taps = tapped(taps, "w", 10, widget, "blocks.0", { kind: "count", delta: 1 })
  taps = tapped(taps, "w", 10, widget, "blocks.1", { kind: "check", id: "milk", done: true })
  expect(tapsOf(taps, "w", 10)).toEqual({ "blocks.0": { count: 6, last: 1 }, "blocks.1": { done: { milk: true } } })
  expect(tapsOf(taps, "w", 11)).toEqual({})
  expect(tapsOf(taps, "other", 10)).toEqual({})
  expect(tapsOf(withValue(taps, "w", 10, "blocks.0", undefined), "w", 10)["blocks.0"]).toBeUndefined()
  expect(tapped(taps, "w", 10, widget, "blocks.9", { kind: "count", delta: 1 })).toBe(taps)
})

test("only words or a drawn code are read as a secret", () => {
  expect(readSecret({ text: "471 902" })).toEqual({ text: "471 902" })
  expect(readSecret({ code: { kind: "qr", modules: ["10", "01"], label: "Ticket" } })).toEqual({
    code: { kind: "qr", modules: ["10", "01"], label: "Ticket" },
  })
  expect(readSecret({ code: { kind: "barcode", bars: [1, 2], label: "Card", caption: "Till" } })).toEqual({
    code: { kind: "barcode", bars: [1, 2], label: "Card", caption: "Till" },
  })
  for (const bad of [
    undefined,
    null,
    {},
    { text: "" },
    { text: 4 },
    { code: { kind: "qr", modules: [1], label: "x" } },
  ])
    expect(readSecret(bad)).toBeUndefined()
})

test("paths of blocks and clocks", () => {
  expect(blockIndex("blocks.3")).toBe(3)
  for (const bad of ["face.buttons.0", "blocks.1.blocks.0", "blocks.-1", "blocks.x"])
    expect(blockIndex(bad)).toBeUndefined()
  expect(hasTimer(widget)).toBe(true)
  expect(hasTimer({ ...widget, blocks: [] })).toBe(false)
})

test("what was opened can be closed, all or one", () => {
  let taps = withValue({}, "a", 1, "blocks.0", { secret: { text: "471" } })
  taps = withValue(taps, "a", 1, "blocks.1", { opening: true })
  taps = withValue(taps, "b", 2, "blocks.0", { secret: { text: "902" } })
  taps = withValue(taps, "b", 2, "blocks.1", { count: 3 })
  expect(concealed(taps, "a", "blocks.0")).toEqual({
    a: { at: 1, values: { "blocks.1": { opening: true } } },
    b: { at: 2, values: { "blocks.0": { secret: { text: "902" } }, "blocks.1": { count: 3 } } },
  })
  const none = concealed(taps)
  expect(none).toEqual({ a: { at: 1, values: {} }, b: { at: 2, values: { "blocks.1": { count: 3 } } } })
  expect(concealed(none)).toBe(none)
})
