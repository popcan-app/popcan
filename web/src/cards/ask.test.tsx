import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import type { SendUsage, Setting } from "../api/api.gen"
import type { Settings } from "../lib/settings"
import { PolicyRows } from "../pages/settings/agent-policy"
import { AskForm } from "./ask-form"
import { AskCard } from "./ask"
import {
  answerRows,
  answersInOutput,
  answerText,
  askCode,
  checkAnswer,
  formOf,
  inboxItemOf,
  readAsk,
  type AskFieldView,
} from "./ask-model"
import { chatCard } from "./chat-cards"

const soon = Math.floor(Date.now() / 1000) + 600
const pay = {
  id: "ask_1",
  kind: "pay",
  status: "pending",
  title: "Pay 12.50 EUR to Shop",
  who: "Skill shop",
  text: "<b>Order 7</b>",
  options: [],
  fields: [],
  payment: { amount: "12.50", currency: "EUR", to: "Shop" },
  expiresAt: soon,
  link: "https://phone.example/inbox/inb_1",
}
const form: AskFieldView[] = [
  { name: "size", kind: "size", label: "Size", options: [{ label: "M" }, { label: "L" }] },
  { name: "day", kind: "date", label: "Day" },
  { name: "count", kind: "integer", label: "Count", min: 1, max: 3 },
  { name: "gift", kind: "boolean", label: "Gift" },
  { name: "where", kind: "address", label: "Where", optional: true },
]
const question = { ...pay, kind: "question", title: "What to buy?", payment: undefined, fields: form }
const meta = { "app.popcan/ask": { code: "c0de" } }
const call = () => Promise.resolve({ text: "" })
const card = (props: object) => renderToStaticMarkup(<AskCard data={pay} meta={meta} call={call} {...props} />)

test("a payment shows what it is bound to and quotes the rest", () => {
  const html = card({})
  expect(html).toContain("12.50 EUR")
  expect(html).toContain("Skill shop asks you to confirm")
  expect(html).toContain("&lt;b&gt;Order 7&lt;/b&gt;")
  expect(html).toContain(">Pay<")
  expect(html).not.toContain("<form")
  expect(html).not.toContain("c0de")
  expect(html).not.toContain("any amount")
})

test("an unknown amount is said out loud", () => {
  for (const payment of [{ to: "Shop" }, { amount: "many", currency: "EUR" }, { amount: "12.50" }]) {
    const html = card({ data: { ...pay, payment } })
    expect(html).toContain("Not known")
    expect(html).toContain("any amount in this run")
  }
})

test("without a code or a call there is only the way to the panel", () => {
  for (const props of [
    { call: undefined },
    { meta: undefined },
    { meta: { code: "c0de" } },
    { meta: { "app.popcan/ask": { code: 1 } } },
    { data: question, meta: undefined },
  ]) {
    const html = card(props)
    expect(html).toContain('href="https://phone.example/inbox/inb_1"')
    expect(html).not.toContain("<button")
    expect(html).not.toContain("<input")
  }
  expect(card({ meta: undefined, open: () => undefined })).toContain("Open in Popcan")
})

test("a finished or late request has no buttons", () => {
  for (const [change, text] of [
    [{ status: "allowed" }, "You allowed it"],
    [{ status: "denied" }, "You said no"],
    [{ status: "expired" }, "too old"],
    [{ expiresAt: 1 }, "too old"],
  ] as const) {
    const html = card({ data: { ...pay, ...change } })
    expect(html).toContain(text)
    expect(html).not.toContain("<button")
  }
})

test("data that is not a request is not drawn", () => {
  for (const bad of [
    undefined,
    [],
    {},
    { ...pay, kind: "grant" },
    { ...pay, status: "open" },
    { ...pay, payment: undefined },
    { ...pay, title: "" },
    { ...question, fields: "size" },
    { ...question, fields: [{ name: "x", kind: "html" }] },
    { ...question, fields: [form[0], form[0]] },
    { ...question, fields: [{ name: "x", kind: "choice", options: [] }] },
    { ...question, fields: [{ name: "x", kind: "choice", options: ["a", "a"] }] },
    { ...question, fields: Array.from({ length: 13 }, (_, i) => ({ name: `f${i}`, kind: "text" })) },
  ])
    expect(readAsk(bad)).toBeUndefined()
  expect(card({ data: {} })).toContain("can&#x27;t be shown here")
  expect(readAsk({ ...pay, link: "javascript:alert(1)" })?.link).toBe("")
})

test("the code is read only from its own place", () => {
  expect(askCode(meta)).toBe("c0de")
  for (const bad of [undefined, {}, { code: "c0de" }, { "app.popcan/signin": { code: "c0de" } }])
    expect(askCode(bad)).toBe("")
})

test("an answer is checked before it is sent", () => {
  const good = { size: "L", day: "2026-12-24", count: "2", gift: "no" }
  expect(checkAnswer(form, good).values).toEqual({ size: "L", day: "2026-12-24", count: 2, gift: false })
  expect(checkAnswer(form, {}).problems).toEqual({ size: "missing", day: "missing", count: "missing", gift: "missing" })
  for (const [name, value] of [
    ["size", "XL"],
    ["day", "tomorrow"],
    ["day", "2026-13-40"],
    ["count", "4"],
    ["count", "1.5"],
    ["count", "1e0"],
    ["gift", "maybe"],
    ["where", "x".repeat(1001)],
  ] as const)
    expect(checkAnswer(form, { ...good, [name]: value }).problems).toEqual({ [name]: "wrong" })
})

test("options and free text are a form of one field", () => {
  const plain = { title: "Which?", fields: [], options: ["A", "B"] }
  expect(checkAnswer(formOf(plain), { answer: "C" }).problems).toEqual({ answer: "wrong" })
  expect(answerText(plain, { answer: "B" })).toBe("B")
  expect(answerText({ fields: form }, { size: "M" })).toBe('{"size":"M"}')
  expect(formOf({ ...plain, options: [] })[0]?.kind).toBe("text")
})

test("the panel draws the same request, its form and its answer", () => {
  expect(chatCard("chat_1", "item_1", { name: "ask", data: pay })).toBeDefined()
  expect(inboxItemOf(pay.link)).toBe("inb_1")
  expect(inboxItemOf("https://phone.example/inbox/../settings")).toBeUndefined()
  const html = renderToStaticMarkup(
    <AskForm label="What to buy?" fields={question.fields} busy={false} onSubmit={() => undefined} />,
  )
  expect(html).toContain("Where (optional)")
  expect(html).toContain('type="date"')
  expect(answerRows(form, "not json")).toBeUndefined()
})

test("options keep their note, their mark and what else is allowed", () => {
  const field = { name: "q1", kind: "choice", label: "Which?", own: true, several: true }
  const options = [{ label: "A", note: "Free", best: true }, "B"]
  const read = readAsk({ ...question, fields: [{ ...field, options }] })?.fields[0]
  expect(read).toMatchObject({ own: true, several: true })
  expect(read?.options).toEqual([{ label: "A", note: "Free", best: true }, { label: "B" }])
})

test("own words are an answer only where they may be", () => {
  const one = { ...form[0]!, own: true }
  const many = { ...one, several: true }
  expect(checkAnswer([one], {}, { size: " XS " }).values).toEqual({ size: "XS" })
  expect(checkAnswer([one], {}, { size: " " }).problems).toEqual({ size: "missing" })
  expect(checkAnswer([one], {}, { size: "x".repeat(1001) }).problems).toEqual({ size: "wrong" })
  expect(checkAnswer([form[0]!], {}, { size: "XS" }).problems).toEqual({ size: "missing" })
  expect(checkAnswer([many], { size: ["M"] }, { size: "XS" }).values).toEqual({ size: ["M", "XS"] })
  expect(checkAnswer([many], { size: [] }).problems).toEqual({ size: "missing" })
  expect(checkAnswer([many], { size: ["XL"] }).problems).toEqual({ size: "wrong" })
})

const tool = (output: unknown, name = "mcp__popcan__ask_owner") => ({ name, output: JSON.stringify(output) })

test("the answers of a call that waited are read from what it returned", () => {
  const answers = [
    { question: "Which size?", answer: "M" },
    { question: "Which colours?", answer: ["Black", "green"], own: true },
    { question: 1, answer: "x" },
  ]
  expect(answersInOutput(tool({ status: "answered", answers }))).toEqual([
    ["Which size?", "M"],
    ["Which colours?", "Black, green"],
  ])
  expect(answersInOutput(tool({ status: "answered", said: "Neither" }))).toEqual([["", "Neither"]])
  expect(answersInOutput(tool({ status: "pending", answers }))).toEqual([])
  expect(answersInOutput(tool({ status: "answered", answers }, "skills_run"))).toEqual([])
  expect(answersInOutput({ name: "ask_owner", output: "{" })).toEqual([])
})

const WARNING =
  "An agent that uses an app can also send, pay or delete by tapping in it. To be sure, close that app to agents on the app&#x27;s page."

const rows = (values: Record<string, string>, usage?: SendUsage) => {
  const s: Settings = {
    ready: true,
    error: undefined,
    get: (k) => values[k] ?? "",
    def: (k) => (k in values ? ({ key: k, value: values[k] } as Setting) : undefined),
    put: () => Promise.resolve(),
    reset: () => Promise.resolve(),
    reload: () => undefined,
  }
  return renderToStaticMarkup(
    <PolicyRows s={s} status={undefined} usage={usage} onApply={() => Promise.resolve(true)} />,
  )
}

test("the warning about tapping stands next to the answers whatever they are", () => {
  for (const spend of ["never", "ask", "limit"]) {
    const html = rows({ "agents.work": "true", "agents.spend": spend, "agents.payLimit": "20" })
    expect(html).toContain(WARNING)
    expect(html.includes("for one payment")).toBe(spend === "limit")
  }
  expect(rows({})).toContain(WARNING)
})

const use = (used: number, limit?: number) => ({ used, limit })

test("the sending limits show what is used, and only while they decide", () => {
  const part = { day: use(3, 5), week: use(9), month: use(9) }
  const usage = { sms: part, mail: part, waiting: [] }
  const answers = { "agents.work": "true", "agents.smsDay": "5", "agents.mailDay": "20" }
  const html = rows({ ...answers, "agents.send": "limit" }, usage)
  for (const text of ["SMS per day", "Mail recipients per day", "3 of 5 today"]) expect(html).toContain(text)
  for (const send of ["never", "ask"])
    expect(rows({ ...answers, "agents.send": send }, usage)).not.toContain("SMS per day")
})
