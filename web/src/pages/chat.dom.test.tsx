import { afterEach, expect, mock, test } from "bun:test"
import { click, settle, type, until, type Mounted } from "../testing/dom"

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
const serveChat = (over: object = {}) =>
  serve({
    "/agent/chats/chat_1": { chat: { ...chat, ...over }, items: [], pending: [], display: 0 },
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
  expect(box.textContent).toContain("1.2K in · 300 out")
  expect(box.textContent).not.toContain("from cache")
})

test("what a chat read again from the cache is said, short to see and whole to hear", async () => {
  setNarrow(true)
  serveChat({ inputTokens: 3_278_465, cachedTokens: 2_900_100, outputTokens: 45_120 })
  app = await openPage("/agent/chat_1", Agent)
  await until(() => heading() === chat.title, "the chat")
  await pick(t("agent.inspector.chat.title"))
  const exact = "3,278,465 in (2,900,100 from cache) · 45,120 out"
  const words = await until(() => document.querySelector(`[title="${exact}"]`), "the counts")
  expect(words.querySelector("[aria-hidden]")?.textContent).toBe("3.3M in (2.9M from cache) · 45K out")
  expect(words.querySelector(".sr-only")?.textContent).toBe(exact)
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

const reply = { id: "2.0", role: "agent", text: "Friday is free.", at: 2 }
const asks = {
  ...waits,
  kind: "question",
  sender: "Claude Code",
  asker: { kind: "agent" },
  title: "Which day?",
  warning: undefined,
  payment: undefined,
  fields: [
    { name: "q1", kind: "choice", label: "Which day?", own: true, options: [{ label: "Friday" }, { label: "Monday" }] },
  ],
}
const field = () => document.querySelector<HTMLTextAreaElement>('[data-slot="chat-composer-input"]')!
const send = () => document.querySelector<HTMLButtonElement>('[data-slot="chat-composer-send"]')
const stop = () => document.querySelector<HTMLButtonElement>('[data-slot="chat-composer-stop"]')
const pills = () => [
  ...document.querySelectorAll<HTMLElement>(`[role=group][aria-label="${t("agentp.chat.replies")}"] button`),
]
const typed = (text: string) => type('[data-slot="chat-composer-input"]', text)

let views = 0
async function openChat(view: object | (() => object), answers: Parameters<typeof serve>[0] = {}) {
  const id = `chat_v${++views}`
  const whole = () => ({
    items: [{ id: "1.0", role: "you", text: "When?", at: 1 }, reply],
    pending: [],
    replies: [],
    display: 0,
    from: 0,
    next: 0,
    ...(typeof view === "function" ? view() : view),
  })
  const sent = serve({
    [`/agent/chats/${id}`]: () => {
      const got = whole() as { chat?: object }
      return { ...got, chat: { ...chat, status: "idle", ...got.chat, id } }
    },
    "/agent/status": { ready: true, running: 1, connectionName: "Model" },
    "/agent/connections": [],
    [`POST /agent/chats/${id}/messages`]: {},
    ...Object.fromEntries(Object.entries(answers).map(([k, v]) => [k.replace("{id}", id), v])),
  })
  app = await openPage(`/agent/${id}`, Agent)
  await until(() => heading() === chat.title, "the chat")
  return { sent, id }
}

for (const narrow of [false, true])
  test(`a tap on a suggested reply fills the box and sends nothing (narrow: ${narrow})`, async () => {
    setNarrow(narrow)
    const { sent } = await openChat({ replies: ["Take Friday", "Is Monday free?"] })
    await until(() => pills().length === 2, "the replies")
    await click(pills()[0]!)
    await until(() => field().value === "Take Friday", "the text in the box")
    expect(pills()).toHaveLength(0)
    expect(sent).toHaveLength(0)
    await until(() => !send()?.disabled, "Send")
    expect(document.activeElement === (narrow ? send() : field())).toBe(true)
    if (!narrow) expect(field().selectionStart).toBe("Take Friday".length)
    await typed("")
    await until(() => pills().length === 2, "the replies again")
    await typed("Something else")
    await click(send()!)
    await until(() => sent.length === 1, "the message")
    expect(field().value).toBe("")
    expect(pills()).toHaveLength(0)
  })

for (const [why, view] of [
  ["the agent works", { chat: { status: "running" } }],
  ["the turn failed", { chat: { status: "failed" } }],
  ["a card is open", { pending: [asks] }],
  ["a message waits", { queued: { text: "Later", files: [], at: 1 } }],
  ["the last word is the owner's", { items: [{ id: "1.0", role: "you", text: "When?", at: 1 }] }],
  ["a program holds the chat", { chat: { source: "client", client: "Shop" } }],
] as const)
  test(`no reply is suggested while ${why}`, async () => {
    setNarrow(false)
    await openChat({ replies: ["Take Friday"], ...view })
    await until(field, "the box")
    await settle()
    expect(pills()).toHaveLength(0)
  })

test("what is typed under the only question answers that card, also while the agent waits for it", async () => {
  setNarrow(false)
  let pending: object[] = [asks]
  const { sent } = await openChat(() => ({ chat: { status: "running" }, pending }), {
    "/inbox/inb_1": () => ({ ...asks, status: "answered", answer: '{"q1":"Any day"}', answeredAt: 3 }),
    "POST /inbox/inb_1/answer": () => {
      pending = []
      return {}
    },
  })
  await until(() => field().placeholder === t("requests.chat.own"), "the box for an answer")
  await typed("Any day")
  await until(() => send()?.disabled === false, "Send")
  await click(send()!)
  await until(() => sent.length === 1, "the answer")
  expect(sent[0]).toMatchObject({
    path: "/inbox/inb_1/answer",
    body: { answer: '{"q1":"Any day"}', nonce: "n0", place: "chat" },
  })
  await until(() => document.querySelectorAll("[data-slot=choice-row]").length === 0, "the card folded")
})

test("an answer that was not taken comes back into the box", async () => {
  setNarrow(false)
  await openChat(
    { pending: [asks] },
    { "POST /inbox/inb_1/answer": () => new Response(JSON.stringify({ detail: "already answered" }), { status: 409 }) },
  )
  await until(() => field().placeholder === t("requests.chat.own"), "the box for an answer")
  await typed("Not on Friday")
  await until(() => send()?.disabled === false, "Send")
  await click(send()!)
  await until(() => field().value === "Not on Friday", "the text back")
})

test("a file is no answer: Send waits, and no reply is suggested beside it", async () => {
  setNarrow(false)
  let pending: object[] = []
  await openChat(() => ({ pending, replies: ["Take Friday"] }), {
    "POST /agent/files": { id: "f1", name: "list.txt", kind: "text", size: 4, type: "text/plain" },
  })
  await until(() => pills().length === 1, "the reply")
  const picker = document.querySelector<HTMLInputElement>("input[type=file]")!
  Object.defineProperty(picker, "files", { configurable: true, value: [new File(["milk"], "list.txt")] })
  pending = [asks]
  picker.dispatchEvent(new Event("change", { bubbles: true }))
  await until(() => document.body.textContent?.includes("list.txt"), "the file")
  expect(pills()).toHaveLength(0)
  await typed("Any day")
  app?.unmount()
  app = await openPage(location.pathname, Agent)
  await until(() => document.body.textContent?.includes(t("agentp.chat.fileAfter")), "why Send waits")
  expect(send()?.disabled).toBe(true)
})

test("beside an approval a text is a message and never an answer", async () => {
  setNarrow(false)
  const { sent, id } = await openChat({ pending: [asks, { ...waits, id: "inb_2" }] })
  await until(() => field().placeholder === t("requests.chat.else"), "the box")
  await typed("Yes, pay")
  await until(() => send()?.disabled === false, "Send")
  await click(send()!)
  await until(() => sent.length === 1, "the message")
  expect(sent[0]).toMatchObject({ path: `/agent/chats/${id}/messages`, body: { text: "Yes, pay", queue: true } })
})

test("while the agent works the next message is sent beside Stop, and one that waits is edited or sent now", async () => {
  setNarrow(false)
  let queued: object | undefined
  const { sent, id } = await openChat(() => ({ chat: { status: "running" }, queued }), {
    "POST /agent/chats/{id}/messages": () => {
      queued = { text: "And milk", files: [], at: 5 }
      return {}
    },
    "DELETE /agent/chats/{id}/next": () => {
      queued = undefined
      return { text: "And milk", files: [] }
    },
    "POST /agent/chats/{id}/next": () => {
      queued = undefined
      return {}
    },
  })
  await until(() => field().placeholder === t("agentp.chat.next.place"), "the box for the next one")
  expect(stop()).toBeTruthy()
  await typed("And milk")
  await until(() => send()?.disabled === false, "Send")
  await click(send()!)
  await until(() => document.body.textContent?.includes(t("agentp.chat.next.waits")), "the message in line")
  expect(send()).toBeNull()
  await click(named(t("agentp.chat.next.edit"), "button")!)
  await until(() => field().value === "And milk", "the text back in the box")
  await until(() => send()?.disabled === false, "Send again")
  await click(send()!)
  await click(await until(() => named(t("agentp.chat.next.now"), "button"), "the message in line again"))
  await until(() => sent.length === 4, "it sent")
  expect(sent.map((s) => `${s.method} ${s.path}`)).toEqual([
    `POST /agent/chats/${id}/messages`,
    `DELETE /agent/chats/${id}/next`,
    `POST /agent/chats/${id}/messages`,
    `POST /agent/chats/${id}/next`,
  ])
})

test("a message kept after a stop says that it was not sent", async () => {
  setNarrow(true)
  await openChat({ queued: { text: "And milk", files: [], at: 5 } })
  await until(() => document.body.textContent?.includes(t("agentp.chat.next.held")), "the kept message")
  expect(named(t("agentp.chat.next.now"), "button")).toBeUndefined()
  expect(named(t("agentp.chat.next.edit"), "button")).toBeDefined()
})

test("a chat is renamed from the first entry of its menu", async () => {
  setNarrow(false)
  let title = chat.title
  const { sent, id } = await openChat(() => ({ chat: { title, status: "running" } }), {
    "PATCH /agent/chats/{id}": (one) => {
      title = (one.body as { title: string }).title
      return {}
    },
  })
  await click(await until(more, "More"))
  const first = await until(() => document.querySelector("[role=menuitem]"), "the menu")
  expect(first.textContent).toBe(t("agentp.chat.rename"))
  await click(first)
  const input = await until(() => document.querySelector<HTMLInputElement>('[role="dialog"] input'), "the name")
  expect(input.value).toBe(chat.title)
  await type('[role="dialog"] input', "  Groceries  ")
  await click(named(t("common.action.save"), "button")!)
  await until(() => heading() === "Groceries", "the new name")
  expect(sent).toEqual([{ method: "PATCH", path: `/agent/chats/${id}`, body: { title: "Groceries" } }])
})

test("the history holds a question with its answer, and the card over the box is gone", async () => {
  setNarrow(false)
  let answered = false
  await openChat(
    () => ({
      items: answered ? [reply, { id: "3.0", role: "you", text: "Monday", question: "Which day?", at: 4 }] : [reply],
      pending: answered ? [] : [asks],
    }),
    {
      "/inbox/inb_1": () => ({ ...asks, status: "answered", answer: '{"q1":"Monday"}', answeredAt: 3 }),
      "POST /inbox/inb_1/answer": () => {
        answered = true
        return {}
      },
    },
  )
  await click(await until(() => document.querySelectorAll("[data-slot=choice-row]")[1], "Monday"))
  const about = await until(
    () => document.querySelector('[data-slot="chat-message-about"]'),
    "the question in the chat",
  )
  expect(about.textContent).toBe("Which day?")
  expect(document.querySelector(`[aria-label="${t("agentp.chat.waiting")}"]`)).toBeNull()
})

test("a reply is read aloud where its message was written, and not one to another device", async () => {
  setNarrow(false)
  const read: string[] = []
  class Line extends EventTarget {
    static readonly OPEN = 1
    readyState = 1
    readonly url: string
    constructor(url: string) {
      super()
      this.url = url
      setTimeout(() => this.dispatchEvent(new Event("open")))
    }
    send(raw: string) {
      if (this.url.endsWith("/voice/speak")) read.push((JSON.parse(raw) as { text: string }).text)
    }
    close() {}
  }
  const before = globalThis.WebSocket
  Object.assign(globalThis, { WebSocket: Line })
  try {
    const items = [{ id: "1.0", role: "you", text: "When?", at: 1 }, reply] as object[]
    const elsewhere = [
      { id: "5.0", role: "you", text: "And from the phone?", at: 5 },
      { id: "6.0", role: "agent", text: "Also on Friday.", at: 6 },
    ]
    let others = elsewhere
    await openChat(() => ({ items: [...items] }), {
      "/shell": { counts: {}, prefs: { "voice.speakReplies": "true" } },
      "POST /agent/chats/{id}/messages": (one) => {
        const n = items.length + 10
        items.push({ id: `${n}.0`, role: "you", text: (one.body as { text: string }).text, at: n })
        items.push({ id: `${n + 1}.0`, role: "agent", text: `Answer ${n}.`, at: n }, ...others)
        return {}
      },
    })
    const says = async (text: string) => {
      const now = items.length
      await typed(text)
      await until(() => send()?.disabled === false, "Send")
      await click(send()!)
      await until(() => items.length > now, "the message")
      const last = (items.at(-1) as { text: string }).text
      await until(() => document.body.textContent?.includes(last), "the reply")
      await settle()
    }
    await says("At noon?")
    expect(read).toEqual([])
    others = []
    await says("In the evening?")
    await until(() => read.length === 1, "the reading")
    expect(read).toEqual([(items.at(-1) as { text: string }).text])
  } finally {
    Object.assign(globalThis, { WebSocket: before })
  }
})

for (const cut of ["goes-on", "rests"] as const)
  test(`a chat says that a restart cut it off, and one that rests goes on with a press (${cut})`, async () => {
    setNarrow(false)
    const id = `chat_${cut}`
    const sent = serve({
      [`/agent/chats/${id}`]: {
        chat: { ...chat, id, status: "failed", error: "interrupted by a restart", cut },
        items: [{ id: "1.0", role: "popcan", said: "restarted", text: "raw words", at: 1 }],
        from: 0,
        next: 2,
        pending: [],
        display: 0,
      },
      "/agent/status": { ready: true, running: 0, connectionName: "Model" },
      "/agent/connections": [],
      [`POST /agent/chats/${id}/messages`]: {},
    })
    app = await openPage(`/agent/${id}`, Agent)
    const words = t(cut === "rests" ? "agentp.chat.cut.rests" : "agentp.chat.cut.goesOn")
    await until(() => document.body.textContent?.includes(words), "the words")
    expect(document.body.textContent).toContain(t("agentp.chat.cut.told"))
    expect(document.body.textContent).not.toContain("raw words")
    const go = named(t("agentp.chat.cut.button"), "button")
    if (cut === "goes-on") {
      expect(go).toBeFalsy()
      return
    }
    await click(go!)
    await until(() => sent.length > 0, "the message")
    expect(sent.map((s) => s.path)).toEqual([`/agent/chats/${id}/messages`])
  })
