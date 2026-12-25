import { expect, test } from "bun:test"
import type { InboxItem } from "../../api/api.gen"
import { answersOf, isQuoted, kindOf, letterOf, rightItems, rowAnswer, settledOf, warningOf } from "./request"
import { elsewhere, newer } from "./use-request"

const NOW = 1_800_000_000_000
const at = NOW / 1000

const item = (over: Partial<InboxItem> = {}): InboxItem => ({
  id: "inb_1",
  kind: "approval",
  status: "pending",
  source: "agent",
  sender: "Skill shop",
  senderKey: "skill:shop",
  title: "Turn on Wi-Fi",
  body: "",
  nonce: "n",
  createdAt: at - 60,
  expiresAt: at + 600,
  asker: { kind: "skill", id: "shop" },
  actions: [],
  options: [],
  thread: [],
  allowText: false,
  canAlways: false,
  needsYou: true,
  reply: false,
  unread: true,
  ...over,
})

const sms = {
  title: "Send an SMS to Marta",
  body: "I will be late",
  details: "From Everyday (+15550100)",
  to: "Marta",
  warning: "sends",
} as const
const mail = {
  title: "Send mail to a@example.com",
  body: "",
  details: "From: me@example.com\nTo: a@example.com, b@example.com\nSubject: Hi\n\nLine one\n\nLine two",
  to: "a@example.com, b@example.com",
  warning: "sends",
} as const
const pay = {
  warning: "pays",
  payment: { amount: "12.50", currency: "EUR", to: "Shop", limit: "5", limitCurrency: "EUR" },
} as const

test("a message is read from what the request is bound to", () => {
  expect(letterOf(item(sms))).toEqual({ channel: "sms", from: "Everyday (+15550100)", to: "Marta", text: sms.body })
  expect(letterOf(item(mail))).toMatchObject({ channel: "mail", subject: "Hi", text: "Line one\n\nLine two" })
  expect(letterOf(item({ ...sms, details: '{"to":"Marta"}' }))).toBeUndefined()
  expect(answersOf(item(mail)).yes).toBe("Send to 2 people")
})

test("each question has one kind", () => {
  const question = { kind: "question" } as const
  const cases: [Partial<InboxItem>, string][] = [
    [pay, "pay"],
    [sms, "send"],
    [{ details: "{}" }, "facts"],
    [{ kind: "signin" }, "signin"],
    [{ ...question, options: ["A", "B"] }, "choose"],
    [{ ...question, options: ["Accept", "Discard"] }, "change"],
    [{ ...question, options: ["Keep", "Revert", "Delete"] }, "choose"],
    [{ ...question, fields: [{ name: "a", kind: "text", label: "A" }] }, "form"],
  ]
  for (const [over, kind] of cases) expect([kindOf(item(over)), over]).toEqual([kind as never, over])
})

test("one tap says yes only to what the row shows whole", () => {
  for (const over of [{}, pay, sms, mail]) expect(rowAnswer(item(over))).toBe("here")
  const long = "x".repeat(321)
  const pages: Partial<InboxItem>[] = [
    { body: "It also turns off mobile data" },
    { details: "{}" },
    { warning: "deletes" },
    { warning: "offline" },
    { warning: "instructions" },
    { calendar: "free" },
    { calendar: "unread", warning: "calendar-unread" },
    { fromVisitors: true },
    { quote: { text: "Hi" } },
    { to: "Marta" },
    { ...pay, body: long },
    { ...pay, details: "{}" },
    { ...pay, payment: { ...pay.payment, amount: "" } },
    { ...pay, payment: { ...pay.payment, unknown: true } },
    { ...pay, payment: { ...pay.payment, to: "" } },
    { ...pay, payment: { ...pay.payment, limit: "" } },
    { ...sms, body: long },
    { ...sms, limit: { channel: "sms", period: "day", used: 5, limit: 5, count: 1 } },
    { kind: "question", options: ["Accept", "Discard"], skill: "shop" },
    { kind: "question", fields: [{ name: "a", kind: "text", label: "A" }] },
    { kind: "question", options: ["A"], body: long },
    { kind: "signin", warning: "signer-changed" },
  ]
  for (const over of pages) expect([rowAnswer(item(over)), over]).toEqual(["page", over])
  for (const over of [{ kind: "signin" }, { kind: "question", options: ["A", "B"] }] as Partial<InboxItem>[])
    expect(rowAnswer(item(over))).toBe("under")
})

test("a stranger's words are quoted and Popcan's are not", () => {
  expect(isQuoted(item({ ...pay, body: "Order 7" }))).toBe(true)
  expect(isQuoted(item({ kind: "question", body: "Which?", asker: { kind: "agent" } }))).toBe(true)
  expect(isQuoted(item({ kind: "question", body: "Which?", asker: { kind: "system" } }))).toBe(false)
  expect(isQuoted(item({ body: "wants to", details: "{}" }))).toBe(false)
  expect(warningOf(item({ warning: "deletes" }))).toBe("This cannot be undone.")
  expect(warningOf(item())).toBeUndefined()
})

test("how a request ended is said as it was", () => {
  const ended = { answeredAt: at - 10, answeredIn: "home" } as const
  const cases: [Partial<InboxItem>, string | undefined, string | RegExp][] = [
    [{}, undefined, ""],
    [{ expiresAt: at - 1 }, "expired", "Nobody answered in time"],
    [{ status: "expired", expiresAt: at + 600 }, "expired", "It no longer needs an answer"],
    [{ ...ended, status: "denied" }, "denied", "You said no"],
    [{ ...ended, status: "allowed" }, "answered", "You allowed it"],
    [{ ...ended, status: "allowed", answer: "allow-always" }, "answered", "You allowed it always"],
    [{ ...ended, ...pay, status: "allowed" }, "answered", "You agreed to pay 12.50 EUR"],
    [{ ...ended, ...sms, status: "allowed" }, "sending", "Popcan is sending it"],
    [{ ...ended, ...sms, status: "allowed", answeredAt: at - 300 }, "answered", "You allowed it"],
    [{ ...ended, ...sms, status: "allowed", result: { state: "done", at } }, "answered", "Sent"],
    [
      { ...ended, ...sms, status: "allowed", result: { state: "failed", at, reason: "No SMS" } },
      "failed",
      "You allowed it, but it did not work",
    ],
    [
      { ...ended, status: "denied", result: { state: "nothing", at, reason: "Changed before" } },
      "nothing",
      "Your answer changed nothing",
    ],
  ]
  for (const [over, outcome, text] of cases) {
    const got = settledOf(item(over), NOW)
    expect([got?.outcome, got?.text ?? ""]).toEqual([outcome, text as string])
  }
  expect(settledOf(item({ ...ended, status: "allowed" }), NOW)?.detail).toStartWith("Answered on Home at")
  expect(settledOf(item({ ...ended, status: "allowed" }), NOW, true)?.detail).toBeUndefined()
  const other = elsewhere(settledOf(item({ ...ended, status: "denied" }), NOW)!)
  expect(other).toMatchObject({ outcome: "denied", text: "You said no already" })
})

test("an older list never turns an answer back into a question", () => {
  const waits = item()
  const said = item({ status: "allowed" })
  expect(newer(waits, said)).toBe(said)
  expect(newer(said, waits)).toBe(said)
  expect(newer(waits, item({ id: "inb_2", status: "allowed" }))).toBe(waits)
  const longer = item({ expiresAt: at + 9000 })
  expect(newer(waits, longer)).toBe(longer)
})

test("rights are named as the skill's page names them, each once", () => {
  const rights = rightItems([{ name: "net" }, { name: "host:example.com" }, { name: "net", skill: "b" }])
  expect(rights.map((r) => r.label)).toEqual(["Make web requests", "Connect to example.com"])
  expect(rightItems([{ name: "app:com.example" }])[0]?.label).toBe("Open and stop com.example")
})
