import { expect, test } from "bun:test"
import { parseWidget } from "@popcan/ui"
import {
  blockIndex,
  hasTimer,
  readSecret,
  tapParams,
  tapped,
  tapsOf,
  untapped,
  withValue,
  type Taps,
} from "./widget-face"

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

test("a tap sends what the guide promises", () => {
  expect(tapParams({ kind: "check", id: "milk", done: true })).toEqual({ id: "milk", done: true })
  expect(tapParams({ kind: "count", delta: 1 })).toEqual({ delta: 1 })
  expect(tapParams({ kind: "count", delta: -1, undo: true })).toEqual({ delta: -1, undo: true })
  expect(tapParams({ kind: "choice", id: "a" })).toEqual({ chosen: "a" })
  expect(tapParams({ kind: "prompt", text: "Hi" })).toEqual({ text: "Hi" })
  expect(tapParams({ kind: "item", id: "x" })).toEqual({ id: "x" })
})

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

const tick = (id: string) => ({ kind: "check", id, done: true }) as const

test("a tap that could not start is taken back alone", () => {
  const one = { kind: "count", delta: 1 } as const
  let taps: Taps = tapped({}, "w", 10, widget, "blocks.1", tick("milk"))
  taps = tapped(taps, "w", 10, widget, "blocks.1", tick("bread"))
  taps = untapped(taps, "w", 10, "blocks.1", tick("milk"), undefined)
  expect(tapsOf(taps, "w", 10)["blocks.1"]).toEqual({ done: { bread: true } })
  taps = tapped(tapped(taps, "w", 10, widget, "blocks.0", one), "w", 10, widget, "blocks.0", one)
  expect(tapsOf(untapped(taps, "w", 10, "blocks.0", one, undefined), "w", 10)["blocks.0"]?.count).toBe(5)
  const text = { kind: "prompt", text: "Hi" } as const
  const sent = withValue(taps, "w", 10, "blocks.2", { sent: true })
  expect(tapsOf(untapped(sent, "w", 10, "blocks.2", text, undefined), "w", 10)["blocks.2"]).toBeUndefined()
  expect(untapped(taps, "w", 11, "blocks.0", one, undefined)).toBe(taps)
})
