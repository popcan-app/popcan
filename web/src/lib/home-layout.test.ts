import { expect, test } from "bun:test"
import type { HomeWidget } from "../api/api.gen"
import { layoutOf, moveWidget } from "./home-layout"

const w = (id: string): HomeWidget => ({
  id,
  source: "s",
  title: id,
  icon: "star",
  accent: "primary",
  size: "s",
  tone: "plain",
  by: "",
  hidden: false,
  builtin: false,
  body: { kind: "text" },
})

test("moveWidget moves within bounds and ignores the rest", () => {
  const items = [w("a"), w("b"), w("c")]
  expect(moveWidget(items, 0, 1).map((x) => x.id)).toEqual(["b", "a", "c"])
  expect(moveWidget(items, 2, -2).map((x) => x.id)).toEqual(["c", "a", "b"])
  expect(moveWidget(items, 0, -1).map((x) => x.id)).toEqual(["a", "b", "c"])
  expect(moveWidget(items, 5, 1).map((x) => x.id)).toEqual(["a", "b", "c"])
  expect(items.map((x) => x.id)).toEqual(["a", "b", "c"])
})

test("layoutOf keeps order and marks hidden widgets", () => {
  expect(layoutOf({ items: [{ ...w("a"), size: "l" }], hidden: [w("b")] })).toEqual([
    { id: "a", size: "l", tone: "plain" },
    { id: "b", size: "s", tone: "plain", hidden: true },
  ])
})
