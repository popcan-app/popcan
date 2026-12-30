import { afterEach, expect, mock, test } from "bun:test"
import { click, type, until, type Mounted } from "../testing/dom"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { heading, holding, named, openPage, restore, serve, setNarrow } = await import("../testing/page")
const { t } = await import("../i18n")
const { default: Agent } = await import("./agent")

class Events extends EventTarget {
  close() {}
}
Object.assign(globalThis, { EventSource: globalThis.EventSource ?? Events })

let app: Mounted | undefined

afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.replaceChildren()
  restore()
})

const chat = {
  id: "chat_1",
  title: "Order the groceries",
  status: "running",
  source: "panel",
  connection: "",
  createdAt: 1,
  updatedAt: 1,
  inputTokens: 1200,
  outputTokens: 300,
}
const serveChat = () =>
  serve({
    "/agent/chats/chat_1": { chat, items: [], pending: [], display: 0 },
    "/agent/status": { ready: true, running: 1, connectionName: "Model" },
    "/agent/connections": [],
    "POST /agent/chats/chat_1/cancel": {},
    "DELETE /agent/chats/chat_1": {},
  })

const more = () => document.querySelector<HTMLElement>('[data-slot="page-header-extra"] [data-slot="more-menu"]')
async function pick(label: string) {
  await click(await until(more, "More"))
  await click(await until(() => named(label, "[role=menuitem]"), label))
}

test("on a narrow screen the chat is alone and what is known about it opens from the menu", async () => {
  setNarrow(true)
  serveChat()
  app = await openPage("/agent/chat_1", Agent)
  await until(() => heading() === chat.title, "the chat")
  expect(document.body.textContent).not.toContain(t("agentp.chat.toolCalls"))
  await pick(t("agent.inspector.chat.title"))
  const box = await until(() => document.querySelector('[role="dialog"]'), "the details")
  expect(box.textContent).toContain(t("agentp.chat.toolCalls"))
  expect(box.textContent).toContain(t("agentp.chat.tokensValue", { input: 1200, output: 300 }))
})

test("a chat is deleted from the menu after a question, in a wide window too", async () => {
  setNarrow(false)
  const sent = serveChat()
  app = await openPage("/agent/chat_1", Agent)
  await until(() => heading() === chat.title, "the chat")
  await pick(t("common.action.delete"))
  const box = await until(() => document.querySelector('[role="alertdialog"]'), "the question")
  expect(sent.some((s) => s.method === "DELETE")).toBe(false)
  await click(named(t("common.action.delete"), "button", box)!)
  await until(() => sent.some((s) => s.method === "DELETE"), "the deletion")
})

const waits = {
  id: "inb_1",
  kind: "approval",
  status: "pending",
  source: "agent",
  sender: "Shop",
  senderKey: "skill:shop",
  title: "Pay the shop",
  body: "",
  nonce: "n0",
  createdAt: 1,
  expiresAt: Math.floor(Date.now() / 1000) + 600,
  asker: { kind: "skill", id: "shop" },
  actions: [],
  options: [],
  thread: [],
  allowText: false,
  canAlways: false,
  needsYou: true,
  reply: false,
  unread: false,
  warning: "pays",
  payment: { amount: "12.50", currency: "EUR", to: "Shop", limit: "5", limitCurrency: "EUR" },
}

const box = () => document.querySelector('[data-slot="chat-composer"]')
const pay = () => holding("12.50", '[aria-label="' + t("agentp.chat.waiting") + '"] button')
const model = () => holding(t("agentp.chat.noModel"), '[data-slot="chat-composer"] button')

test("while a question waits the box is one line, and its button steps back when the owner writes", async () => {
  setNarrow(true)
  serve({
    "/agent/chats/chat_1": { chat: { ...chat, status: "waiting" }, items: [], pending: [waits], display: 0 },
    "/agent/status": { ready: true, running: 1, connectionName: "Model" },
    "/agent/connections": [],
    "/inbox/inb_1": waits,
  })
  app = await openPage("/agent/chat_1", Agent)
  const filled = (await until(pay, "Pay")).className
  expect(box()?.getAttribute("data-variant")).toBe("line")
  expect(model()).toBeFalsy()
  const field = document.querySelector("textarea")
  await type("textarea", "Is there a cheaper one?")
  await until(() => box()?.getAttribute("data-variant") === "framed", "the whole box")
  expect(model()).toBeTruthy()
  expect(document.querySelector("textarea")).toBe(field)
  expect(pay()?.className).not.toBe(filled)
  await type("textarea", "")
  await until(() => box()?.getAttribute("data-variant") === "line", "one line again")
  expect(pay()?.className).toBe(filled)
})

for (const kept of [false, true])
  test(`a chat says that it waits for the phone, and one press hands it over (taken over: ${kept})`, async () => {
    setNarrow(false)
    const id = kept ? "chat_kept" : "chat_used"
    let screen: { kept: boolean } | undefined = { kept }
    const sent = serve({
      [`/agent/chats/${id}`]: () => ({ chat: { ...chat, id }, items: [], pending: [], display: 0, screen }),
      "/agent/status": { ready: true, running: 1, connectionName: "Model" },
      "/agent/connections": [],
      [`POST /agent/chats/${id}/screen`]: () => {
        screen = undefined
        return {}
      },
    })
    app = await openPage(`/agent/${id}`, Agent)
    const give = await until(() => named(t("agentp.chat.phone.give"), "button"), "the button")
    expect(document.body.textContent).toContain(t(kept ? "agentp.chat.phone.kept" : "agentp.chat.phone.used"))
    await click(give)
    await until(() => !named(t("agentp.chat.phone.give"), "button"), "no more waiting")
    expect(sent.map((s) => s.path)).toEqual([`/agent/chats/${id}/screen`])
  })
