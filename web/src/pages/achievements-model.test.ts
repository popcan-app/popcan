import { expect, test } from "bun:test"
import type { LinkAchievement } from "../api/api.gen"
import { ALL, categoryTabs, freshOnes, inTab, levelOf, LEVELS, SECRET, unlockedMs } from "./achievements-model"

const a = (over: Partial<LinkAchievement>): LinkAchievement => ({
  slug: "first-boot",
  category: "devices",
  colors: { base: "", ink: "", tab: "", accent: "" },
  current: 0,
  description: "",
  hidden: false,
  points: 10,
  rarityBp: 0,
  rarityNew: false,
  secret: false,
  tabIcon: "",
  target: 1,
  tier: "bronze",
  title: "",
  unlocked: false,
  ...over,
})

test("categoryTabs orders known categories, then others, with Secret last", () => {
  const items = [
    a({ category: "zeta" }),
    a({ category: "data" }),
    a({ category: "devices" }),
    a({ category: "agents", secret: true }),
    a({ category: "alpha" }),
  ]
  expect(categoryTabs(items)).toEqual([ALL, "devices", "agents", "data", "alpha", "zeta", SECRET])
  expect(categoryTabs([a({}), a({ category: SECRET })])).toEqual([ALL, "devices", SECRET])
  expect(categoryTabs([])).toEqual([ALL])
})

test("inTab", () => {
  const s = a({ secret: true, hidden: true })
  expect(inTab(s, ALL)).toBe(true)
  expect(inTab(s, SECRET)).toBe(true)
  expect(inTab(s, "devices")).toBe(true)
  expect(inTab(a({}), SECRET)).toBe(false)
  expect(inTab(a({ category: SECRET }), SECRET)).toBe(true)
  expect(inTab(a({}), "agents")).toBe(false)
})

test("levelOf", () => {
  for (const [points, max, want] of [
    [0, 0, { level: 1, next: 1, toNext: 0 }],
    [0, 100, { level: 1, next: 5, toNext: 5 }],
    [5, 100, { level: 2, next: 15, toNext: 10 }],
    [155, 430, { level: 4, next: 215, toNext: 60 }],
    [100, 100, { level: LEVELS, next: 100, toNext: 0 }],
    [999, 100, { level: LEVELS, next: 100, toNext: 0 }],
    [-5, 100, { level: 1, next: 5, toNext: 5 }],
    [Number.NaN, 100, { level: 1, next: 5, toNext: 5 }],
  ] as const)
    expect(levelOf(points, max)).toEqual(want)
})

test("unlockedMs reads plain dates only", () => {
  expect(unlockedMs(a({ unlockedAt: "2026-12-01" }))).toBe(Date.UTC(2026, 11, 1))
  for (const unlockedAt of [undefined, "", "yesterday", "2026-12-01T00:00:00Z", "12/01/2026"])
    expect(unlockedMs(a({ unlockedAt }))).toBeUndefined()
})

test("freshOnes picks recent unlocks, newest first, capped", () => {
  const now = Date.UTC(2026, 11, 5, 12)
  const items = [
    a({ slug: "old", unlocked: true, unlockedAt: "2026-11-20" }),
    a({ slug: "b", unlocked: true, unlockedAt: "2026-12-04" }),
    a({ slug: "c", unlocked: true, unlockedAt: "2026-12-05" }),
    a({ slug: "locked", unlockedAt: "2026-12-05" }),
    a({ slug: "future", unlocked: true, unlockedAt: "2026-12-09" }),
    a({ slug: "a", unlocked: true, unlockedAt: "2026-12-04" }),
  ]
  expect(freshOnes(items, now).map((x) => x.slug)).toEqual(["c", "a", "b"])
  expect(freshOnes(items, now, 1).map((x) => x.slug)).toEqual(["c"])
})
