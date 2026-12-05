import { expect, test } from "bun:test"
import type { LinkSupportRegion } from "../api/api.gen"
import { firstAmount, regionFor } from "./support-model"

const r = (region: string): LinkSupportRegion => ({ region, currency: "EUR", monthly: [300], oneTime: [500] })

test("regionFor prefers the catch-all region", () => {
  for (const [regions, want] of [
    [[], undefined],
    [[r("eu")], "eu"],
    [[r("eu"), r("*")], "*"],
  ] as const)
    expect(regionFor(regions)?.region).toBe(want)
})

test("firstAmount picks the second preset like the design, falling back", () => {
  for (const [amounts, want] of [
    [[300, 500, 1000], 500],
    [[700], 700],
    [[], 500],
  ] as const)
    expect(firstAmount(amounts)).toBe(want)
})
