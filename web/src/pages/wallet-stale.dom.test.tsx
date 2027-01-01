import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import type { WalletItem } from "../api/api.gen"
import { until, type Mounted } from "../testing/dom"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { heading, holding, openPage, restore, serve, setNarrow } = await import("../testing/page")
const { click } = await import("../testing/dom")
const { t } = await import("../i18n")
const { default: Wallet } = await import("./wallet")

const card = (id: string, title: string, balance: string): WalletItem => ({
  id,
  kind: "card",
  title,
  balance,
  actionRefs: {},
  actions: [],
  by: { kind: "agent" },
  codeFormat: "none",
  createdAt: 1,
  data: {},
  hasAction: false,
  hasSecret: false,
  status: "active",
  updatedAt: 1,
})

class Stream extends EventTarget {
  static all: Stream[] = []
  readyState = 0
  readonly url: string
  constructor(url: string) {
    super()
    this.url = url
    Stream.all.push(this)
  }
  close() {
    this.readyState = 2
  }
}

let app: Mounted | undefined
let cards: WalletItem[] = []
let stamp = 1
let stamps = 0
const silent = globalThis.EventSource

beforeEach(() => {
  cards = [card("wal_a", "Greenleaf", "100"), card("wal_b", "Bean and Co", "7")]
  stamp = 1
  stamps = 0
  Stream.all = []
  Object.assign(globalThis, { EventSource: Stream })
  const none = { items: [], total: 0, all: 0, ready: 0, canTurnOn: 0, types: [], categories: [] }
  const one = (id: string) => () => cards.find((c) => c.id === id)
  serve({
    "/wallet": () => ({ counts: { card: cards.length }, needs: [], total: cards.length }),
    "/wallet/changes": () => {
      stamps++
      return { stamp: String(stamp) }
    },
    "/wallet/items": (_: unknown, url: URL) => ({ items: url.searchParams.get("kind") === "card" ? cards : [] }),
    "/wallet/items/wal_a": one("wal_a"),
    "/wallet/items/wal_b": one("wal_b"),
    "/wallet/items/wal_a/transactions": [],
    "/wallet/items/wal_b/transactions": [],
    "/wallet/items/wal_a/offers": none,
    "/wallet/items/wal_b/offers": none,
  })
})

afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.replaceChildren()
  Object.assign(globalThis, { EventSource: silent })
  restore()
})

const change = (next: WalletItem[]) => {
  cards = next
  stamp++
}
const look = () => document.dispatchEvent(new Event("visibilitychange"))
const stack = (name: string) => holding(name, '[data-slot="loyalty-card-stack"] button')

test("a card opened by a link leaves the page when it is removed", async () => {
  setNarrow(true)
  app = await openPage("/wallet?item=wal_a", Wallet)
  await until(() => heading() === "Greenleaf" && stamps > 0, "the card")
  await new Promise((done) => setTimeout(done, 20))
  change(cards.slice(1))
  look()
  await until(() => heading() === t("shell.section.wallet"), "the list")
  await until(() => stack("Bean"), "the other card")
  expect(stack("Greenleaf")).toBeUndefined()
})

test("a card picked from the list leaves the page when it is removed", async () => {
  setNarrow(false)
  app = await openPage("/wallet", Wallet)
  await click(await until(() => stack("Greenleaf"), "the card"))
  await until(() => holding("Greenleaf", "h2") && stamps > 0, "its page")
  await new Promise((done) => setTimeout(done, 20))
  change(cards.slice(1))
  look()
  await until(() => holding("Bean", "h2"), "the other card")
  expect(document.body.textContent).not.toContain("Greenleaf")
})

test("one stream serves the whole page, and nothing is asked on a clock while it is up", async () => {
  setNarrow(false)
  app = await openPage("/wallet?item=wal_a", Wallet)
  await until(() => holding("Greenleaf", "h2"), "the card")
  const streams = Stream.all.filter((s) => s.url.includes("/wallet/events") && s.readyState !== 2)
  expect(streams).toHaveLength(1)
  streams[0]!.readyState = 1
  streams[0]!.dispatchEvent(new Event("open"))
  await new Promise((done) => setTimeout(done, 20))
  const before = stamps
  change([card("wal_a", "Greenleaf", "55"), ...cards.slice(1)])
  streams[0]!.dispatchEvent(new MessageEvent("change", { data: "{}" }))
  streams[0]!.dispatchEvent(new MessageEvent("message", { data: "{}" }))
  await until(() => document.querySelector('[data-slot="wallet-face"]')?.textContent?.includes("55"), "the new balance")
  look()
  await new Promise((done) => setTimeout(done, 20))
  expect(stamps).toBe(before)
})
