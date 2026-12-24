import { expect, test } from "bun:test"
import type { PageAnswer, PageBlock } from "../api/api.gen"
import {
  MAX_PICKED,
  cellText,
  keyId,
  livePicks,
  namesOf,
  orderOf,
  pageNotice,
  pagePath,
  partsOf,
  pictureOf,
  repick,
  took,
  type Picked,
} from "./pages-model"

const row = (key: unknown): Picked => ({ id: keyId(key), key })

test("picked rows of other pages of a table stay, with their keys as they were", () => {
  const old = [row(1), row("1"), row(2)]
  expect(old.map((p) => p.id)).toEqual(["1", '"1"', "2"])
  expect(repick(old, ["1", '"1"', "9"], [row(9), row(10)])).toEqual([row(1), row("1"), row(9)])
  expect(repick(old, [], [row(9)])).toEqual([])
})

test("no more rows are picked than a button takes", () => {
  const many = Array.from({ length: 80 }, (_, i) => row(i))
  expect(
    repick(
      [],
      many.map((p) => p.id),
      many,
    ),
  ).toHaveLength(MAX_PICKED)
})

test("picks of cards that are gone are dropped, also inside tabs", () => {
  const blocks: PageBlock[] = [
    { type: "table", id: "orders", select: true },
    {
      type: "tabs",
      tabs: [{ label: "A", blocks: [{ type: "grid", id: "finds", select: true, items: [{ id: "a", title: "A" }] }] }],
    },
  ]
  const picks = { orders: [row(1)], finds: [row("a"), row("b")], old: [row(3)] }
  expect(livePicks(picks, blocks)).toEqual({ orders: [row(1)], finds: [row("a")] })
})

test("widgets next to each other share a grid", () => {
  const w: PageBlock = { type: "widget" }
  const parts = partsOf([w, w, { type: "text", text: "x" }, w])
  expect(parts.map((p) => (p.kind === "widgets" ? p.blocks.length : p.block.type))).toEqual([2, "text", 1])
})

test("only pictures of this server are drawn", () => {
  const id = "a".repeat(64)
  expect(pictureOf(`/media/${id}`)).toBe(`/media/${id}`)
  for (const bad of [
    undefined,
    "https://x.example/a.png",
    `//x.example/media/${id}`,
    "/media/../api",
    `/media/${id}?x`,
    "data:image/png,x",
  ])
    expect(pictureOf(bad)).toBeUndefined()
})

test("cells are shown by the kind of their column", () => {
  expect(cellText("text", null)).toBe("—")
  expect(cellText("bool", 0)).toBe("No")
  expect(cellText("bool", true)).toBe("Yes")
  expect(cellText("date", "soon")).toBe("soon")
  expect(cellText("text", 5)).toBe("5")
  expect(cellText("time", 1_760_000_000)).toContain("2025")
})

test("a sort becomes the order of the table", () => {
  expect(orderOf(null)).toBeUndefined()
  expect(orderOf({ column: "price", direction: "desc" })).toEqual({ column: "price", desc: true })
})

test("a page has an address of its own", () => {
  expect(pagePath({ skill: "leaf", name: "finds" })).toBe("/pages/leaf/finds")
})

const said = (a: PageAnswer) => pageNotice({ kind: "answer", answer: a }, "Order")

test("the owner hears what a press did", () => {
  expect(said({ outcome: "started", run: "run_x" })).toEqual({ ok: true, text: "Order started" })
  expect(said({ outcome: "confirm", inbox: "in_1" })).toMatchObject({ ok: true, inbox: "in_1" })
  expect(said({ outcome: "stale", reason: "changed" })?.text).toContain("The page changed")
  expect(said({ outcome: "refused", reason: "agent" })?.ok).toBe(false)
  expect(said({ outcome: "refused", reason: "not_approved" })?.text).toContain("approval")
  expect(said({ outcome: "asked", chat: "c" })).toBeUndefined()
  expect(said({ outcome: "done", run: "run_x" })?.ok).toBe(true)
  expect(said({ outcome: "done" })).toBeUndefined()
  expect(pageNotice({ kind: "lost" }, "Order")?.ok).toBe(false)
})

test("picked rows are let go only when they went along", () => {
  expect(took({ kind: "answer", answer: { outcome: "started" } })).toBe(true)
  expect(took({ kind: "answer", answer: { outcome: "refused", reason: "busy" } })).toBe(false)
  expect(took({ kind: "lost" })).toBe(false)
})

test("tabs with one label are still two tabs", () => {
  expect(new Set(namesOf(["A", "A", "B"])).size).toBe(3)
})
