import { expect, test } from "bun:test"
import type { StashSlot, StashSummary } from "../api/api.gen"
import { emptySlots, slotDetail, slotId, slotOptions } from "./vault-slots-model"

const entry = (id: string, kind: StashSummary["kind"]): StashSummary => ({
  by: { kind: "you" },
  id,
  isRef: false,
  kind,
  name: id,
  slug: id,
  updatedAt: 0,
})

const slot = (over: Partial<StashSlot>): StashSlot => ({
  key: "shop",
  profile: 0,
  kind: "account",
  title: "Shop",
  fields: ["login", "password"],
  apps: ["com.example.shop"],
  sites: [],
  skills: ["shop"],
  updatedAt: 0,
  ...over,
})

const entries = [entry("a", "password"), entry("b", "card"), entry("c", "key"), entry("d", "persona")]

const ids = (s: StashSlot) => slotOptions(s, entries).map((o) => o.id)

test("a slot offers only the entries that fit its kind", () => {
  expect(ids(slot({}))).toEqual(["a"])
  expect(ids(slot({ kind: "secret" }))).toEqual(["a", "c"])
  expect(ids(slot({ kind: "card" }))).toEqual(["b"])
})

test("the entry in a slot stays offered when the list does not hold it", () => {
  const s = slot({ entry: { id: "z", kind: "password", name: "Old" } })
  expect(slotOptions(s, entries)).toEqual([
    { id: "z", name: "Old" },
    { id: "a", name: "a" },
  ])
})

test("empty slots are counted, and profiles keep their slots apart", () => {
  const filled = slot({ entry: { id: "a", kind: "password", name: "A" } })
  expect(emptySlots([slot({}), filled, slot({ profile: 10 })])).toBe(2)
  expect(slotId(slot({}))).not.toBe(slotId(slot({ profile: 10 })))
})

test("a slot says who uses it and where", () => {
  expect(slotDetail(slot({ skills: ["shop", "bank"], sites: ["example.com"], profile: 10 }))).toBe(
    "Used by shop, bank · com.example.shop, example.com · Android profile 10",
  )
  expect(slotDetail(slot({ skills: [] }))).toBe("No skill uses it any more · com.example.shop")
})

test("two logins of one name are told apart", () => {
  const twin = (username: string): StashSummary => ({ ...entry(username, "password"), name: "Shop", username })
  expect(slotOptions(slot({}), [twin("kim"), twin("bo")]).map((o) => o.name)).toEqual(["Shop · kim", "Shop · bo"])
})
