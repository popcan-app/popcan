import { afterEach, expect, mock, test } from "bun:test"
import { click, until, type Mounted } from "../testing/dom"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { heading, named, openPage, restore, serve, setNarrow } = await import("../testing/page")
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
