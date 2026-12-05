import { expect, test } from "bun:test"
import type { LinkHostingPlan, LinkHostingProvider } from "../api/api.gen"
import { isHostingSort, planCount, planView, providerView, type HostingText } from "./hosting-model"

const text: HostingText = {
  badge: (s) => `badge:${s}`,
  cpu: (n) => `${n} vCPU`,
  size: (gb) => `${gb} GB`,
  disk: (gb, kind) => `${gb} GB ${kind}`,
  perHour: (price) => `${price} hourly`,
  perYear: (price) => `${price} yearly`,
  promo: "Promo code",
}

const plan = (over: Partial<LinkHostingPlan>): LinkHostingPlan => ({
  id: "lb-4",
  badges: [],
  cpu: 4,
  currency: "EUR",
  diskGb: 160,
  diskKind: "nvme",
  location: "fra",
  period: "month",
  priceMinor: 990,
  ramMb: 8192,
  trafficTb: 20,
  href: "https://popcan.app/r/larchbox/lb-4",
  ...over,
})

const provider = (over: Partial<LinkHostingProvider>): LinkHostingProvider => ({
  slug: "larchbox",
  badges: [],
  description: "Dedicated cores.",
  locations: ["fra", "hel"],
  plans: [plan({})],
  region: "eu",
  href: "https://popcan.app/r/larchbox",
  ...over,
})

test("planView formats specs and price", () => {
  expect(planView(plan({}), "en", text)).toEqual({
    id: "lb-4",
    name: "Lb 4",
    cpu: "4 vCPU",
    memory: "8 GB",
    disk: "160 GB nvme",
    region: "fra",
    price: "€9.90",
    href: "https://popcan.app/r/larchbox/lb-4",
    featured: undefined,
  })
  const cases: [Partial<LinkHostingPlan>, "memory" | "price" | "featured", string | boolean | undefined][] = [
    [{ ramMb: 1536 }, "memory", "1.5 GB"],
    [{ period: "year", priceMinor: 9900 }, "price", "€99.00 yearly"],
    [{ period: "hour", priceMinor: 2 }, "price", "€0.02 hourly"],
    [{ period: "" }, "price", "€9.90"],
    [{ period: "<b>fortnight</b>" }, "price", "€9.90"],
    [{ badges: ["recommended"] }, "featured", true],
    [{ badges: ["cheap"] }, "featured", undefined],
  ]
  for (const [over, key, want] of cases) expect(planView(plan(over), "en", text)[key]).toBe(want)
})

test("providerView keeps the server's referral link and drops foreign logos", () => {
  const sha = "f".repeat(64)
  const v = providerView(
    provider({ badges: ["popular", "new"], promoCode: "POPCAN-1M", logo: `/api/v1/link/assets/${sha}` }),
    "en",
    text,
  )
  expect(v).toMatchObject({
    id: "larchbox",
    name: "Larchbox",
    regions: ["fra", "hel"],
    badge: "badge:popular",
    promo: { title: "Promo code", code: "POPCAN-1M" },
    href: "https://popcan.app/r/larchbox",
    logo: `/api/v1/link/assets/${sha}`,
  })
  expect(providerView(provider({ logo: "https://cdn.example/logo.svg" }), "en", text).logo).toBeUndefined()
  expect(providerView(provider({ locations: [] }), "en", text).regions).toEqual(["eu"])
  expect(providerView(provider({ locations: [], region: "" }), "en", text).regions).toEqual([])
  expect(providerView(provider({}), "en", text).promo).toBeUndefined()
  expect(providerView(provider({}), "en", text).badge).toBeUndefined()
})

test("planCount and isHostingSort", () => {
  expect(planCount([{ plans: [1, 2] }, { plans: [] }, { plans: [3] }])).toBe(3)
  expect(planCount([])).toBe(0)
  expect(isHostingSort("price")).toBe(true)
  expect(isHostingSort("popular")).toBe(true)
  expect(isHostingSort("cheapest")).toBe(false)
})
