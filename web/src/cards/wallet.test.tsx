import { expect, setSystemTime, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { chatCard } from "./chat-cards"
import { DRAWN, mutate } from "./testkit"
import { WalletCard } from "./wallet"
import { readWallet } from "./wallet-card-model"

const sha = "c".repeat(64)
const png = "data:image/png;base64,iVBORw0KGgo="
const loyalty = {
  id: "wal_1",
  kind: "card",
  title: "Loyalty",
  app: "Greenleaf",
  subtitle: "Club",
  status: "active",
  balance: "335",
  unit: "pts",
  color: "#1a2b3c",
  picture: `asset:${sha}`,
  number: "4006381333931",
  code: { bars: [2, 1, 1, 3] },
  inPopcan: false,
}
const ticket = {
  id: "wal_2",
  kind: "ticket",
  title: "<img src=x>",
  status: "active",
  deadline: 1_800_000_000,
  fields: [{ label: "Seat", value: "12" }],
  number: "SECRET-9",
  code: { bars: [1, 2] },
  inPopcan: true,
}
const order = { id: "wal_3", kind: "order", title: "Shoes", status: "active", steps: ["Paid", "Sent", "Here"], step: 1 }
const data = (items: unknown[], over = {}) => ({
  items,
  total: items.length,
  more: false,
  readAt: 1_800_000_100,
  link: "https://phone.example/wallet",
  ...over,
})
const draw = (d: unknown, props = {}) => renderToStaticMarkup(<WalletCard data={d} {...props} />)

test("items are drawn as Wallet faces, with a loyalty card's code behind a press", () => {
  const html = draw(data([loyalty, ticket, order], { saved: "added" }), { images: { [sha]: png } })
  for (const text of ["Greenleaf", "335", "Show code", png, "Added to your Wallet", "Seat", "Paid", "As of"])
    expect(html).toContain(text)
  expect(html).toContain("&lt;img src=x&gt;")
  expect(html).toContain('href="https://phone.example/wallet"')
  expect(html).not.toContain("Card barcode")
  expect(html).not.toContain("4006381333931")
})

test("another item's code is not drawn even if it comes", () => {
  const html = draw(data([ticket]))
  expect(html).not.toContain("SECRET-9")
  expect(html).not.toContain("Card barcode")
  expect(html).toContain("The code is in Popcan.")
})

test("pictures come from the answer in a client and from the server in the panel", () => {
  expect(draw(data([loyalty]), { images: {} })).not.toContain("<img")
  expect(draw(data([loyalty]))).not.toContain("/media/")
  expect(draw(data([{ ...loyalty, picture: "asset:../x" }]), { panel: true })).not.toContain("<img")
  const html = renderToStaticMarkup(<>{chatCard("c", "1.0", { name: "wallet", data: data([loyalty]) })}</>)
  expect(html).toContain(`/media/${sha}`)
  expect(html).not.toContain("<iframe")
})

test("empty, long, hostile and right-to-left lists", () => {
  expect(draw(data([]))).toContain("Nothing in your Wallet matches")
  const many = Array.from({ length: 40 }, (_, i) => ({ ...order, id: `w${i}`, title: "ש".repeat(900) }))
  expect(readWallet(data(many))?.items.length).toBe(12)
  expect(draw(data(many))).toContain("28 more items in Popcan")
  expect(draw(data([order], { link: "javascript:alert(1)" }))).not.toContain("href")
  for (const bad of [undefined, {}, data([{ kind: "gun" }])]) expect(draw(bad)).toContain("can&#x27;t be shown here")
  let drawn = 0
  for (const raw of mutate(data([loyalty, ticket, order]), 1500))
    if (readWallet(raw) && (drawn += 1) <= DRAWN) draw(raw)
})

const sample: { card: { items: object[] }; offers: { items: object[] } } = await Bun.file(
  new URL("testdata/wallet.json", import.meta.url),
).json()
const plain = (html: string) =>
  html
    .replaceAll(/<span class="sr-only">.*?<\/span>/g, "")
    .replaceAll(/<[^>]+>/g, " ")
    .replaceAll(/\s+/g, " ")

test("a shop is one card with a strip of its offers and what it holds", () => {
  const html = draw(sample.card)
  const text = plain(html)
  expect(html.match(/data-slot="shop-card-compact"/g)).toHaveLength(1)
  expect(html).not.toContain("wallet-face")
  expect(html.match(/data-slot="offer-picture"/g)).toHaveLength(5)
  for (const words of [
    "Loyalty card, Gold",
    "points, €12.40",
    "-39%",
    "9 ready for you, 3 to turn on.",
    "396 offers, 53 purchases.",
  ])
    expect(text).toContain(words)
})

test("offers are rows, and one that ended is grey and says when", () => {
  setSystemTime(new Date(1_799_000_000_000))
  try {
    const html = draw(sample.offers)
    const rows = html.split('data-slot="offer-row"').slice(1).map(plain)
    expect(rows).toHaveLength(7)
    expect(html).not.toContain("wallet-face")
    expect(plain(html)).toContain("Greenleaf, Dairy and eggs 54")
    expect(plain(html)).toContain("All 54 in Popcan")
    expect(rows[2]).toContain("Coupon, Any one pack")
    expect(rows[2]).toContain("On, until")
    expect(rows[3]).toContain("Turn on by")
    expect(rows[4]).toContain("from")
    expect(rows[5]).toContain("+200 points")
    expect(rows[6]).toContain("Ended")
    expect(html.match(/data-ended=""/g)).toHaveLength(1)
    setSystemTime(new Date(1_799_500_000_000))
    expect(draw(sample.offers).match(/data-ended=""/g)).toHaveLength(6)
  } finally {
    setSystemTime()
  }
})

test("a shop's answers with broken parts are drawn or refused, never a crash", () => {
  for (const one of [sample.card, sample.offers]) {
    let drawn = 0
    for (const raw of mutate(one, 1500)) if (readWallet(raw) && (drawn += 1) <= DRAWN) draw(raw)
  }
  const broken = { ...sample.card.items[0], strip: [1, null, { id: 4 }, { title: "Tea", discount: 4e9 }], counts: "x" }
  const item = readWallet(data([broken]))?.items[0]
  expect(item?.strip).toHaveLength(1)
  expect(item?.strip[0]?.discount).toBe(0)
  expect(item?.counts).toBeUndefined()
})
