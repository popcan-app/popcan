import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import type { PageBlock } from "../api/api.gen"
import { PageBlocks, type PageScope } from "./page-blocks"
import { keyId } from "./pages-model"

const never = () => {
  throw new Error("pressed while drawing")
}
const scope = (over: Partial<PageScope> = {}): PageScope => ({
  skill: "leaf",
  name: "finds",
  rev: 0,
  paused: false,
  picks: {},
  pressed: {},
  sending: new Set(),
  onPick: never,
  onPress: never,
  onAsk: never,
  onTable: never,
  captures: {},
  onCapture: never,
  ...over,
})
const draw = (blocks: PageBlock[], over?: Partial<PageScope>) =>
  renderToStaticMarkup(<PageBlocks blocks={blocks} scope={scope(over)} />)

const picture = `/media/${"a".repeat(64)}`
const grid: PageBlock = {
  type: "grid",
  id: "finds",
  select: true,
  items: [
    {
      id: "a",
      title: "<b>Cup</b>",
      value: "12 €",
      image: picture,
      button: { label: "Order", action: "leaf#order", tap: "a".repeat(16) },
    },
    { id: "b", title: "Bowl", image: "https://x.example/p.png" },
  ],
}

test("cards are words and pictures of this server", () => {
  const html = draw([grid])
  expect(html).toContain("&lt;b&gt;Cup&lt;/b&gt;")
  expect(html).toContain(`src="${picture}"`)
  expect(html).not.toContain("x.example")
})

test("a button that takes rows waits for them and says how many go along", () => {
  const button: PageBlock = { type: "button", label: "Order", action: "leaf#order", from: "finds", tap: "b".repeat(16) }
  expect(draw([button])).toMatch(/disabled[^>]*>.*Order/s)
  expect(draw([button], { picks: { finds: [{ id: keyId("a"), key: "a" }] } })).toContain("(1)")
})

test("nothing can be pressed while the skill is paused", () => {
  const ask: PageBlock = { type: "ask", label: "Compare", tap: "c".repeat(16) }
  expect(draw([ask])).not.toContain("disabled=")
  expect(draw([ask], { paused: true })).toContain("disabled=")
})

test("a payment points at Inbox and a failure says so", () => {
  const tap = "d".repeat(16)
  const button: PageBlock = { type: "button", label: "Pay", action: "leaf#pay", tap }
  expect(draw([button], { pressed: { [tap]: { at: 1, status: "waiting", inbox: "in_1" } } })).toContain("Inbox")
  expect(draw([button], { pressed: { [tap]: { at: 1, status: "failed" } } })).toContain("Did not work")
})

test("every block type is drawn, tables and widgets too", () => {
  const html = draw([
    { type: "heading", level: 2, text: "Today" },
    { type: "text", text: "**Two** finds" },
    { type: "table", id: "orders", title: "Orders", select: true },
    { type: "image", src: picture, alt: "A cup", caption: "The cup" },
    {
      type: "tabs",
      tabs: [
        { label: "One", blocks: [{ type: "text", text: "first" }] },
        { label: "Two", blocks: [] },
      ],
    },
    {
      type: "widget",
      widget: { version: 1, id: "w", title: "Balance", blocks: [{ type: "stat", value: "12" } as never] },
    },
  ])
  for (const part of ["Today", "<strong>Two</strong>", "Orders", "The cup", "first", "Balance"])
    expect(html).toContain(part)
})

test("a capture takes a picture from the camera and shows what became of it", () => {
  const tap = "e".repeat(16)
  const block: PageBlock = { type: "capture", mode: "qr", action: "leaf#scan", label: "Ticket", tap }
  const html = draw([block])
  expect(html).toContain('data-mode="qr"')
  expect(html).toContain('capture="environment"')
  expect(html).toContain('accept="image/*"')
  expect(html).toContain("Ticket")
  expect(draw([block], { captures: { [tap]: "sending" } })).toContain('data-status="sending"')
  expect(draw([block], { captures: { [tap]: "error" } })).toContain('data-status="error"')
  expect(draw([block], { paused: true })).toContain("disabled")
  expect(draw([{ type: "capture", mode: "video" as "qr", tap }])).toContain("newer panel")
  expect(draw([{ type: "capture", mode: "qr" }])).toContain("newer panel")
})
