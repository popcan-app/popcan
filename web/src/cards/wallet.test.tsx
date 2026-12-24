import { expect, test } from "bun:test"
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
  app: "IKI",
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

test("items are drawn as Wallet faces, with a loyalty card's code", () => {
  const html = draw(data([loyalty, ticket, order], { saved: "added" }), { images: { [sha]: png } })
  for (const text of [
    "IKI",
    "335",
    "Card barcode",
    "4006381333931",
    png,
    "Added to your Wallet",
    "Seat",
    "Paid",
    "As of",
  ])
    expect(html).toContain(text)
  expect(html).toContain("&lt;img src=x&gt;")
  expect(html).toContain('href="https://phone.example/wallet"')
  expect(html).not.toContain("<button")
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
