import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import type { InboxItem } from "../api/api.gen"
import { ChatRequest } from "./agent-approval"

const sms: InboxItem = {
  id: "inb_1",
  kind: "approval",
  status: "pending",
  source: "agent",
  sender: "Built-in agent",
  senderKey: "agent",
  title: "Send an SMS to +1 555 0100",
  body: "I will be late, start without me",
  nonce: "n",
  createdAt: 1,
  expiresAt: 4_000_000_000,
  asker: { kind: "agent" },
  actions: [],
  options: [],
  thread: [],
  allowText: false,
  canAlways: false,
  needsYou: true,
  reply: false,
  unread: true,
}

const draw = (item: InboxItem) => renderToStaticMarkup(<ChatRequest item={item} onDone={() => undefined} />)

test("a request under a chat always shows what it would send", () => {
  expect(draw(sms)).toContain(sms.body)
  expect(draw({ ...sms, details: '{"line":"tl_1"}' })).toContain(sms.body)
  expect(draw({ ...sms, payment: { amount: "1.00", currency: "EUR", to: "Shop" } })).toContain(sms.body)
})
