import { expect, test } from "bun:test"
import type { LinkHostingPlan, LinkHostingProvider } from "../api/api.gen"
import { isHostingSort, planCount, planView, promoView, providerView, type HostingText } from "./hosting-model"

const text: HostingText = {
  badge: (s) => `badge:${s}`,
  cpu: (n) => `${n} vCPU`,
  size: (gb) => `${gb} GB`,
  disk: (gb, kind) => `${gb} GB ${kind}`,
  perHour: (price) => `${price} hourly`,
  perYear: (price) => `${price} yearly`,
  promo: "Promo code",
  offer: "Offer",
}

const plan = (over: Partial<LinkHostingPlan>): LinkHostingPlan => ({
  id: "lb-4",
  name: "lb-4",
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
  name: "larchbox",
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

test("a disk of an unknown kind shows its size alone", () => {
  const shown = { ...text, disk: (gb: number, kind: string) => (kind ? `${gb} GB ${kind}` : text.size(gb)) }
  expect(planView(plan({ diskKind: "" }), "en", shown).disk).toBe("160 GB")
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

test("names come from the bundle and fall back to humanized slugs and ids", () => {
  expect(providerView(provider({ name: "Larch Box" }), "en", text).name).toBe("Larch Box")
  expect(providerView(provider({ name: "" }), "en", text).name).toBe("Larchbox")
  expect(providerView(provider({ name: "  " }), "en", text).name).toBe("Larchbox")
  expect(planView(plan({ name: "Starter" }), "en", text).name).toBe("Starter")
  expect(planView(plan({ name: "" }), "en", text).name).toBe("Lb 4")
  const v = providerView(provider({ name: "Larch Box", plans: [plan({ name: "Starter" })] }), "en", text)
  expect(v.plans[0]?.name).toBe("Starter")
})

test("promo shows the bundle's title and text, then the code alone", () => {
  for (const [over, want] of [
    [{}, undefined],
    [{ promoCode: "POPCAN" }, { title: "Promo code", text: undefined, code: "POPCAN" }],
    [{ promoTitle: "First month free" }, { title: "First month free", text: undefined, code: undefined }],
    [
      { promoTitle: "First month free", promoText: "New accounts.\nEU only.", promoCode: "POPCAN" },
      { title: "First month free", text: "New accounts.\nEU only.", code: "POPCAN" },
    ],
    [{ promoText: "Only text" }, { title: "Offer", text: "Only text", code: undefined }],
    [
      { promoText: "Only text", promoCode: "POPCAN" },
      { title: "Promo code", text: "Only text", code: "POPCAN" },
    ],
  ] as const) {
    expect(promoView(provider(over), text)).toEqual(want)
    expect(providerView(provider(over), "en", text).promo).toEqual(want)
  }
})

test("hostile names and promo texts stay inert text and bounded", () => {
  const bidi = "Larch\u202egnp.exe"
  const html = "<img src=x onerror=alert(1)>"
  const ctrl = "a\u0000b\u0007c"
  const v = providerView(
    provider({ name: bidi, promoTitle: html, promoText: ctrl, plans: [plan({ name: `${html}${bidi}` })] }),
    "en",
    text,
  )
  expect(v.name).toBe(bidi)
  expect(v.promo).toEqual({ title: html, text: ctrl, code: undefined })
  expect(v.plans[0]?.name).toBe(`${html}${bidi}`)
  const giant = providerView(
    provider({
      name: "x".repeat(100_000),
      promoTitle: "y".repeat(100_000),
      promoText: "😀".repeat(100_000),
      plans: [plan({ name: "z".repeat(100_000) })],
    }),
    "en",
    text,
  )
  expect(giant.name.length).toBe(120)
  expect(giant.promo?.title.length).toBe(160)
  expect(Array.from(giant.promo?.text ?? "").length).toBe(1000)
  expect(giant.plans[0]?.name.length).toBe(120)
})
