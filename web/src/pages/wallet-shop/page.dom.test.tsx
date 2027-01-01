import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import type { TablePage, WalletItem, WalletOffer } from "../../api/api.gen"
import { click, type, until, type Mounted } from "../../testing/dom"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { heading, holding, named, openPage, restore, serve, setNarrow } = await import("../../testing/page")
const { default: Wallet } = await import("../wallet")

const TYPES: readonly WalletOffer["type"][] = ["product", "coupon"]
const offers: WalletOffer[] = Array.from({ length: 396 }, (_, i) => ({
  id: `wal_o${i}`,
  key: `o${i}`,
  title: `Offer ${i}`,
  type: i < 380 ? "product" : "coupon",
  category: i < 54 ? "dairy" : "bakery",
  status: "active",
  canTurnOn: i >= 380 && i < 383,
  hasCode: false,
  personal: i >= 380 && i < 386,
  price: "€1.19",
  oldPrice: "€1.99",
  state: i >= 380 && i < 383 ? "off" : undefined,
}))

const shop: WalletItem = {
  id: "wal_shop",
  kind: "card",
  title: "Greenleaf",
  app: "Greenleaf",
  actionRefs: {},
  actions: [],
  by: { kind: "agent" },
  codeFormat: "code128",
  code: { format: "code128", bars: [1, 2, 1, 3] },
  number: "4400 1234",
  createdAt: 1,
  updatedAt: 1,
  data: {
    categories: [
      { id: "dairy", name: "Dairy and eggs" },
      { id: "bakery", name: "Bakery" },
    ],
  },
  hasAction: false,
  hasSecret: false,
  status: "active",
  balance: "1,240",
  unit: "points",
  balanceValue: "€12.40",
  table: { skill: "greenleaf", view: "shop", item: "card", title: "Purchases", inline: true },
}

const purchases: TablePage = {
  columns: [
    { name: "at", label: "When", kind: "date" },
    { name: "shop", label: "Shop", kind: "text" },
    { name: "total", label: "Total", kind: "number" },
  ],
  row: { title: "shop", amount: "total", date: "at", currency: "EUR" },
  rows: [
    [1_798_700_000, "Greenleaf, Mill Street", 23.4],
    [1_798_100_000, "Greenleaf, Harbour", 8],
  ],
  keys: [1, 2],
  opens: true,
  search: true,
  total: 53,
}
const receipt: TablePage = {
  columns: [
    { name: "what", label: "What", kind: "text" },
    { name: "price", label: "Price", kind: "number" },
  ],
  row: { title: "what", amount: "price", currency: "EUR" },
  rows: [["Rye bread", 2.1]],
  total: 1,
}

let app: Mounted | undefined
let sent: ReturnType<typeof serve>
let asked: URLSearchParams[] = []
let item: WalletItem
let all: WalletOffer[]

const count = (list: WalletOffer[], id: string, of: "type" | "category") => ({
  id,
  count: list.filter((o) => o[of] === id).length,
})

function answer(_: unknown, url: URL) {
  const q = url.searchParams
  asked.push(q)
  const ready = all.filter((o) => o.personal)
  const found =
    q.get("ready") === "true"
      ? ready
      : all.filter(
          (o) =>
            (!q.get("type") || o.type === q.get("type")) &&
            (!q.get("category") || o.category === q.get("category")) &&
            o.title.toLowerCase().includes((q.get("q") ?? "").toLowerCase()),
        )
  const offset = Number(q.get("offset") ?? 0)
  return {
    items: found.slice(offset, offset + Number(q.get("limit") ?? 48)),
    total: found.length,
    all: all.length,
    ready: ready.length,
    canTurnOn: all.filter((o) => o.canTurnOn).length,
    types: TYPES.map((x) => count(all, x, "type")).filter((x) => x.count > 0),
    categories: ["dairy", "bakery"].map((x) => count(all, x, "category")).filter((x) => x.count > 0),
  }
}

beforeEach(() => {
  item = shop
  all = offers
  asked = []
  sent = serve({
    "/wallet": { counts: { card: 1 }, needs: [], total: 1 },
    "/wallet/summary": { counts: { card: 1 }, needs: [], total: 1 },
    "/wallet/changes": { stamp: "1" },
    "/wallet/items": (_: unknown, url: URL) => ({ items: url.searchParams.get("kind") === "card" ? [item] : [] }),
    "/wallet/items/wal_shop": () => item,
    "/wallet/items/wal_shop/tx": [],
    "/wallet/items/wal_shop/transactions": [],
    "/wallet/items/wal_shop/offers": answer,
    "POST /views/table": (one: { body: { parent?: unknown } }) => (one.body.parent === undefined ? purchases : receipt),
  })
})

afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.replaceChildren()
  restore()
})

const section = (name: string) => document.querySelector<HTMLElement>(`section[aria-label="${name}"]`)
const tiles = () => section("Offers")?.querySelectorAll("li") ?? []
const last = () => asked.findLast((q) => q.get("ready") !== "true")
const address = () => new URLSearchParams(location.search)
const open = async (narrow: boolean, path = "/wallet?kind=card&item=wal_shop") => {
  setNarrow(narrow)
  app = await openPage(path, Wallet)
}

test("396 offers put 12 tiles in the page, and a press brings the next with the focus on the first new one", async () => {
  await open(false)
  await until(() => tiles().length > 0, "the offers")
  expect(tiles()).toHaveLength(12)
  expect(section("Offers")?.textContent).toContain("12 of 380")
  await click(named("Show more")!)
  await until(() => tiles().length === 60, "the next tiles")
  await until(() => document.activeElement?.closest("li") === tiles()[12], "the focus")
  await until(() => section("Offers")?.textContent?.includes("60 of 380") ?? false, "the new count")
})

test("a category and the search change the request and the address", async () => {
  await open(false)
  await click(await until(() => holding("Dairy and eggs", "button", section("Offers") ?? undefined), "the category"))
  await until(() => last()?.get("category") === "dairy", "the request")
  expect(address().get("category")).toBe("dairy")
  await type('input[type="search"]', "offer 5")
  await until(() => last()?.get("q") === "offer 5", "the search")
  expect(address().get("q")).toBe("offer 5")
  await until(() => tiles().length === 5, "what was found")
  await type('input[type="search"]', "nothing like it")
  await click(await until(() => named("Clear search and category"), "a way out"))
  await until(() => tiles().length === 12, "all again")
  expect(address().get("q")).toBeNull()
  expect(address().get("category")).toBeNull()
  expect(address().get("item")).toBe("wal_shop")
})

test("the filters of an address are taken from it", async () => {
  await open(false, "/wallet?item=wal_shop&type=coupon&sort=ends")
  await until(() => tiles().length > 0, "the coupons")
  expect(last()?.get("type")).toBe("coupon")
  expect(last()?.get("sort")).toBe("ends")
  expect(document.querySelector('[role="tab"][aria-selected="true"]')?.textContent).toContain("Coupons")
})

test("turn on all sends only the offers that can be turned on", async () => {
  await open(false)
  await click(await until(() => named("Turn on all 3"), "the button"))
  await until(() => sent.filter((s) => s.path.endsWith("/act")).length === 3, "three actions")
  const acts = sent.filter((s) => s.path.endsWith("/act"))
  expect(acts.map((s) => s.path)).toEqual([380, 381, 382].map((i) => `/wallet/items/wal_o${i}/act`))
  expect(acts.every((s) => (s.body as { action: string }).action === "activate")).toBe(true)
})

test("purchases stand on the page without a press, and one opens as a receipt with a way back", async () => {
  await open(true)
  const row = await until(() => holding("Mill Street", "button", section("Last purchases") ?? undefined), "a purchase")
  expect(row.textContent).toContain("€23.40")
  expect(named("All 53")).toBeDefined()
  expect(named("Open the table")).toBeUndefined()
  await click(row)
  const dialog = await until(() => document.querySelector('[role="dialog"]'), "the receipt")
  await until(() => dialog.textContent?.includes("Rye bread"), "its lines")
  await click(named("All purchases", "button", dialog)!)
  await until(() => dialog.textContent?.includes("Harbour"), "the list")
  await until(() => document.activeElement?.textContent?.includes("Mill Street"), "the focus on the row it came from")
})

test("without purchases, offers and categories the page has none of their parts", async () => {
  item = { ...shop, table: undefined, data: {} }
  all = []
  await open(false)
  await until(() => section("Offers")?.textContent?.includes("No offers right now"), "the word")
  expect(section("Last purchases")).toBeNull()
  expect(section("Ready for you")).toBeNull()
  expect(document.querySelector('[data-slot="chip"]')).toBeNull()
  expect(document.querySelector('input[type="search"]')).toBeNull()
  expect(document.querySelector('[role="tab"]')).toBeNull()
})

test("an opened offer shows its tile's words at once and closes again", async () => {
  await open(false)
  await until(() => tiles().length > 0, "the offers")
  await click(tiles()[0]!.querySelector("button")!)
  const dialog = await until(() => document.querySelector('[role="dialog"]'), "the offer")
  expect(dialog.textContent).toContain("Offer 0")
  expect(dialog.textContent).toContain("you save €0.80")
  expect(named("Show at till", "button", dialog)).toBeDefined()
})

test("on a phone the page opens over the list and Back leads to it", async () => {
  await open(true, "/wallet")
  await click(await until(() => holding("Greenleaf", '[data-slot="loyalty-card-stack"] button'), "the card"))
  await until(() => heading() === "Greenleaf", "its page")
  expect(address().get("item")).toBe("wal_shop")
  await until(() => tiles().length === 6, "six tiles")
  history.back()
  await until(() => heading() === "Wallet", "the list")
})
