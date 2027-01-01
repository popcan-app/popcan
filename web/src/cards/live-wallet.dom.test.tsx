import { afterEach, expect, test } from "bun:test"
import { mount, until, type Mounted } from "../testing/dom"

const { restore, serve } = await import("../testing/page")
const { chatCard } = await import("./chat-cards")

const card = (id: string, title: string, balance: string) => ({
  id,
  kind: "card",
  title,
  app: title,
  balance,
  data: {},
})
const offer = { id: "wal_o", kind: "offer", title: "Ground coffee", status: "active" }
const answer = (items: object[]) => ({
  items,
  total: items.length,
  more: false,
  readAt: 1_799_000_000,
  link: "https://phone.example/wallet",
})

let app: Mounted | undefined
afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.replaceChildren()
  restore()
})

const show = (items: object[]) => {
  app = mount(chatCard("c", "1.0", { name: "wallet", data: answer(items) }))
}
const text = () => document.body.textContent ?? ""

test("a card that left the Wallet leaves the chat, the others get today's balance", async () => {
  serve({ "/wallet/changes": { stamp: "1" }, "/wallet/items": { items: [card("wal_b", "Bean and Co", "9")] } })
  show([card("wal_a", "Greenleaf", "100"), card("wal_b", "Bean and Co", "7")])
  await until(() => text().includes("Bean and Co") && !text().includes("Greenleaf"), "without the removed card")
  const shops = document.querySelectorAll('[data-slot="shop-card-compact"]')
  expect(shops).toHaveLength(1)
  expect(shops[0]?.textContent).toContain("9")
})

test("when every card is gone the chat says so", async () => {
  serve({ "/wallet/changes": { stamp: "1" }, "/wallet/items": { items: [] } })
  show([card("wal_a", "Greenleaf", "100")])
  await until(() => text().includes("No longer in your Wallet"), "the word")
  expect(text()).not.toContain("Greenleaf")
})

test("an answer with offers alone asks for nothing", async () => {
  let asked = 0
  serve({ "/wallet/items": () => ({ items: [], asked: ++asked }) })
  show([offer])
  await until(() => text().includes("Ground coffee"), "the offer")
  await new Promise((done) => setTimeout(done, 20))
  expect(asked).toBe(0)
  expect(text()).toContain("Ground coffee")
})
