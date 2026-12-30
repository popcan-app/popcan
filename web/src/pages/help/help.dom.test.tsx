import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import type { TicketConversation, TicketEntry, TicketHelp, TicketTalk } from "../../api/api.gen"
import { button, byText, click, press, type as typed, until, type Mounted } from "../../testing/dom"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { heading, holding, named, openPage, restore, serve, setNarrow } = await import("../../testing/page")
const { t } = await import("../../i18n")
const { default: Help } = await import(".")
const { default: Home } = await import("../home")
const { default: Support } = await import("../support")
const { LinkIdentity } = await import("../settings/link-id")
const { navigate } = await import("../../lib/router")

const T1 = "a".repeat(26)
const T2 = "b".repeat(26)
const IDS = ["phone", "sign-in", "address", "agents", "calls", "apps", "payment", "security", "other"] as const

const talk = (over: Partial<TicketTalk> = {}): TicketTalk => ({
  ticket: T1,
  number: "P-AAAAAAAA",
  topic: "phone",
  ours: false,
  state: "waits-us",
  closing: false,
  mayWrite: true,
  changedAt: 1_798_000_000,
  unread: 0,
  missing: false,
  elsewhere: false,
  ...over,
})
const own = (over: Partial<TicketEntry> = {}): TicketEntry => ({
  id: "e1",
  from: "you",
  at: 1_798_000_000,
  text: "The phone stays dark",
  status: "arrived",
  ...over,
})
const theirs: TicketEntry = { id: "m1", from: "support", at: 1_798_000_100, text: "See https://example.com <b>now</b>" }

const base: TicketHelp = {
  shown: true,
  link: "on",
  mode: "open",
  topics: IDS.map((id) => ({ id, mayWrite: true })),
  limits: { active: 2, unanswered: 5, perDay: 3, text: 100 },
  articles: [
    { id: "restart", topic: "phone", title: "Start the phone again", body: "Open Phone.\nPress Restart." },
    { id: "bill", topic: "payment", title: "Where is my receipt", body: "In your mail." },
  ],
  talks: [],
  unread: 0,
  onTheirWay: 0,
  clockWrong: false,
  version: "1.2.3",
}

let app: Mounted | undefined
let help: TicketHelp
let entries: TicketEntry[]
let refuse: Response | undefined
let sent: ReturnType<typeof serve>

const talkOf = (ticket: string): TicketConversation | undefined => {
  const found = help.talks.find((o) => o.ticket === ticket)
  return found && { ...found, entries }
}
const refusal = (code: string) =>
  new Response(JSON.stringify({ detail: "no", code }), {
    status: 409,
    headers: { "Content-Type": "application/json" },
  })

beforeEach(() => {
  help = structuredClone(base)
  entries = [own()]
  refuse = undefined
  sent = serve({
    "/tickets": () => help,
    "/tickets/checks": (_: unknown, url: URL) => ({
      checks:
        url.searchParams.get("topic") === "phone"
          ? [
              { id: "memory", result: "warn", detail: "Only 1 GB is free" },
              { id: "phone", result: "ok", detail: "" },
            ]
          : [],
    }),
    "/link": { id: "pop1abc", identity: true },
    [`/tickets/${T1}`]: () => talkOf(T1),
    [`/tickets/${T2}`]: () => talkOf(T2),
    "PUT /tickets/draft": (one: { body: TicketHelp["draft"] }) => {
      help.draft = one.body
      return {}
    },
    "POST /tickets": () => {
      if (refuse) return refuse
      help.talks = [talk({ state: "sending" })]
      return talkOf(T1)
    },
    [`POST /tickets/${T1}/messages`]: (one: { body: { text: string } }) => {
      if (refuse) return refuse
      entries = [...entries, own({ id: "e2", text: one.body.text, status: "on-its-way" })]
      return talkOf(T1)
    },
    [`POST /tickets/${T1}/close`]: () => {
      help.talks = [talk({ closing: true })]
      return talkOf(T1)
    },
    [`DELETE /tickets/${T1}`]: () => {
      help.talks = [talk({ state: "deleted", closedBy: "you", mayWrite: false })]
      return {}
    },
  })
})

afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.replaceChildren()
  restore()
})

const has = (text: string) => document.body.textContent?.includes(text)
const says = (text: string) => until(() => has(text), text)
const sentTo = (method: string, path: string) => sent.filter((s) => s.method === method && s.path === path)
const boxes = () =>
  [...document.querySelectorAll<HTMLElement>('[role="checkbox"]')].map((b) => [
    document.querySelector(`label[for="${b.id}"]`)?.textContent,
    b.getAttribute("aria-checked"),
  ])
const at = () => location.pathname + location.search

for (const narrow of [false, true])
  test(`articles and checks come first, then the letter with everything that goes along (${narrow ? "390 px" : "wide"})`, async () => {
    setNarrow(narrow)
    app = await openPage("/help", Help)
    await click(await button(t("help.topic.phone")))
    await until(() => heading() === t("help.topic.phone"), "the topic")
    const article = await button("Start the phone again")
    expect(article.getAttribute("aria-expanded")).toBe("false")
    article.focus()
    await press("Enter")
    expect(article.getAttribute("aria-expanded")).toBe("true")
    await click(await button(t("help.article.didNotHelp")))
    expect(named(t("help.article.didNotHelp"))?.getAttribute("aria-pressed")).toBe("true")
    await says("Only 1 GB is free")
    await click(await button(t("help.write.button")))
    await until(() => heading() === t("help.write.button"), "the letter")
    await until(() => boxes().length === 4, "what goes along")
    expect(boxes()).toEqual([
      ["Popcan 1.2.3", "true"],
      ["Did not help: Start the phone again", "true"],
      ["Memory: Check", "true"],
      ["Phone: OK", "true"],
    ])
    await says("pop1abc")
    expect(has("Only 1 GB is free")).toBe(false)
    expect(has(t("help.safety"))).toBe(true)
    const text = `The phone stays dark, ${narrow}`
    await typed("textarea", text)
    expect(document.querySelector("label")?.textContent).toBe(t("help.write.label"))
    const memory = [...document.querySelectorAll('[role="checkbox"]')][2]
    if (memory) await click(memory)
    await click(await button(t("help.write.send")))
    await until(() => at() === `/help?ticket=${T1}`, "the ticket")
    expect(sentTo("POST", "/tickets").map((s) => s.body)).toEqual([
      {
        topic: "phone",
        text,
        once: expect.stringMatching(/^[0-9a-f]{32}$/),
        about: { version: "1.2.3", articles: ["restart"], checks: [{ id: "phone", result: "ok" }] },
      },
    ])
  })

test("the draft is kept, and comes back with what was left out", async () => {
  help.draft = { topic: "phone", text: "Half a letter", about: { checks: [{ id: "phone", result: "ok" }] } }
  app = await openPage("/help", Help)
  await click(await until(() => holding(t("help.draft.open")), "the draft"))
  await until(() => boxes().length === 3, "what goes along")
  expect(document.querySelector("textarea")?.value).toBe("Half a letter")
  expect(boxes().map(([, on]) => on)).toEqual(["false", "false", "true"])
  await typed("textarea", "A whole letter")
  app.unmount()
  app = undefined
  await until(() => sentTo("PUT", "/tickets/draft").length > 0, "the draft on the server")
  expect(sentTo("PUT", "/tickets/draft").at(-1)?.body).toMatchObject({ topic: "phone", text: "A whole letter" })
})

test("what was written is there again after a look at another page", async () => {
  app = await openPage("/help?topic=other&write=1", ({ match }) =>
    match.query.has("away") ? <h1>Away</h1> : <Help match={match} />,
  )
  await typed("textarea", "Half a letter")
  navigate("/help?away=1")
  await until(() => heading() === "Away", "the other page")
  navigate("/help?topic=other&write=1")
  await until(() => document.querySelector("textarea")?.value === "Half a letter", "the text")
})

test("whoever forgets the ID hears of the letters that will not arrive", async () => {
  help.onTheirWay = 2
  app = await openPage("/help", () => (
    <>
      <h1>ID</h1>
      <LinkIdentity />
    </>
  ))
  await click(await button(t("linkid.forget.confirm")))
  await says(t("linkid.lettersLost", { count: 2 }))
})

test("a refused letter says why and stays", async () => {
  refuse = refusal("day")
  app = await openPage("/help?topic=other&write=1", Help)
  await typed("textarea", "Something else")
  await click(await button(t("help.write.send")))
  await says(t("help.why.day", { count: 3 }))
  expect(document.querySelector('[role="alert"]')?.textContent).toBe(t("help.why.day", { count: 3 }))
  expect(document.querySelector("textarea")?.value).toBe("Something else")
})

test("a text that is too long cannot be sent", async () => {
  app = await openPage("/help?topic=other&write=1", Help)
  await typed("textarea", "ж".repeat(51))
  await says(t("help.write.tooLong", { count: 1 }))
  expect(named(t("help.write.send"))?.hasAttribute("disabled")).toBe(true)
  expect(document.querySelector("textarea")?.getAttribute("aria-invalid")).toBe("true")
})

test("payment opens the letter at once", async () => {
  app = await openPage("/help?topic=payment", Help)
  await until(() => document.querySelector("textarea"), "the letter")
  expect(has("Where is my receipt")).toBe(true)
})

test("articles stay when nobody can write, with the line of popcan.app", async () => {
  help.mode = "help"
  help.line = "Back on Monday"
  help.topics = help.topics.map((o) => (o.id === "payment" ? o : { ...o, mayWrite: false, why: "mode" }))
  app = await openPage("/help", Help)
  await says("Back on Monday")
  expect(holding(t("help.topic.phone"))).toBeDefined()
  expect(holding(t("help.topic.agents"))).toBeUndefined()
  expect(named(t("help.main.notHere"))).toBeUndefined()
  await click(await button(t("help.topic.phone")))
  await button("Start the phone again")
  expect(named(t("help.write.button"))).toBeUndefined()
  expect(has("Back on Monday")).toBe(true)
})

test("messages of both sides are plain text, and only support has the mark", async () => {
  help.talks = [talk({ state: "waits-you", unread: 1 })]
  help.unread = 1
  entries = [own({ about: { version: "1.2.3", articles: ["restart"] } }), theirs]
  app = await openPage(`/help?ticket=${T1}`, Help)
  const list = await until(() => document.querySelector(`ol[aria-label="${t("help.ticket.messages")}"]`), "messages")
  const [mine, answer] = list.children
  expect(answer?.textContent).toContain("popcan.app")
  expect(answer?.textContent).toContain("See https://example.com <b>now</b>")
  expect(answer?.querySelector("a, b")).toBeNull()
  expect(mine?.textContent).toContain(t("help.entry.arrived"))
  expect(mine?.textContent).not.toContain("popcan.app")
  expect(mine?.querySelector("details")?.textContent).toContain("Did not help: Start the phone again")
  expect(has(t("help.state.waitsYou"))).toBe(true)
  expect(has(t("help.safety"))).toBe(true)
})

test("a later state is not shown, and a later reason says that it was not accepted", async () => {
  help.talks = [talk({ state: "other" })]
  entries = [own({ status: "refused", why: "unknown" })]
  app = await openPage(`/help?ticket=${T1}`, Help)
  await says("Not accepted. Update Popcan.")
  expect(byText("*", "P-AAAAAAAA")).toBeDefined()
})

test("Use again asks before it takes the place of a draft", async () => {
  help.talks = [talk({ state: "refused", mayWrite: false, why: "active" })]
  help.draft = { topic: "agents", text: "Another letter" }
  entries = [own({ status: "refused", why: "active" })]
  app = await openPage(`/help?ticket=${T1}`, Help)
  await click(await button(t("help.entry.again")))
  await says(t("help.draft.replaceTitle"))
  await click(await button(t("help.draft.replace")))
  await until(() => at() === "/help?topic=phone&write=1", "the letter")
  await until(() => document.querySelector("textarea")?.value === "The phone stays dark", "the text")
})

test("a second text goes into the ticket, and a refused one stays in the field", async () => {
  help.talks = [talk()]
  app = await openPage(`/help?ticket=${T1}`, Help)
  await typed("textarea", "It is on again")
  await click(await button(t("help.write.send")))
  await says(t("help.entry.onItsWay"))
  expect(document.querySelector("textarea")?.value).toBe("")
  refuse = refusal("unanswered")
  await typed("textarea", "And one more")
  await click(await button(t("help.write.send")))
  await says(t("help.why.unanswered"))
  expect(document.querySelector("textarea")?.value).toBe("And one more")
})

test("the same letter sent again after a lost answer has the same word, a later one has another", async () => {
  help.talks = [talk()]
  app = await openPage(`/help?ticket=${T1}`, Help)
  const words = () => sentTo("POST", `/tickets/${T1}/messages`).map((s) => (s.body as { once: string }).once)
  const send = async (count: number) => {
    await click(await button(t("help.write.send")))
    await until(() => words().length === count, `${count} requests`)
  }
  refuse = new Response("", { status: 502 })
  await typed("textarea", "Thanks")
  await send(1)
  await until(() => document.querySelector('[role="alert"]'), "the error")
  refuse = undefined
  await send(2)
  await until(() => document.querySelector("textarea")?.value === "", "an empty field")
  await typed("textarea", "Thanks")
  await send(3)
  const [first, second, third] = words()
  expect(second).toBe(first)
  expect(third).not.toBe(first)
})

async function fromMenu(label: string) {
  await click(await until(() => document.querySelector<HTMLElement>('[data-slot="more-menu"]'), "More"))
  await click(await until(() => named(label, "[role=menuitem]"), label))
}

test("a ticket is closed at once and deleted after a question", async () => {
  help.talks = [talk()]
  app = await openPage(`/help?ticket=${T1}`, Help)
  await says("The phone stays dark")
  await fromMenu(t("help.ticket.close"))
  await says(t("help.end.closing"))
  await fromMenu(t("help.ticket.delete"))
  await says(t("help.delete.question"))
  expect(sentTo("DELETE", `/tickets/${T1}`)).toHaveLength(0)
  const question = await until(() => document.querySelector('[role="alertdialog"]'), "the question")
  const yes = named(t("help.ticket.delete"), "button", question)
  if (yes) await click(yes)
  await until(() => at() === "/help", "the list")
  await says(t("help.state.deleted"))
})

test("a closed ticket says how it ended and until when it can be opened again", async () => {
  help.talks = [talk({ state: "closed", closedBy: "us", reopenUntil: 1_799_000_000 })]
  app = await openPage(`/help?ticket=${T1}`, Help)
  await says(t("help.end.closed.us"))
  expect(has("to open it again")).toBe(true)
  expect(document.querySelector("textarea")).not.toBeNull()
})

test("a ticket that is not there says so", async () => {
  app = await openPage(`/help?ticket=${T2}`, Help)
  await says(t("help.ticket.gone"))
})

test("while popcan.app is off the page says so and offers nothing, but keeps the tickets", async () => {
  help = {
    ...help,
    shown: false,
    link: "off",
    mode: undefined,
    articles: [],
    topics: IDS.map((id) => ({ id, mayWrite: false, why: "off" })),
    talks: [talk()],
  }
  app = await openPage("/help", Help)
  await says(t("help.line.off"))
  expect(document.querySelector("#help-topics")).toBeNull()
  expect(holding("P-AAAAAAAA")).toBeDefined()
})

test("what keeps letters from passing is said, with the way out", async () => {
  help = { ...help, link: "held", clockWrong: true, noNewsSince: 1_798_000_000 }
  app = await openPage("/help", Help)
  await says(t("help.line.held"))
  expect(has(t("help.line.clock"))).toBe(true)
  expect(has("No news from popcan.app since")).toBe(true)
  await click(await button(t("help.line.heldAction")))
  expect(at()).toBe("/settings/servers/take")
})

test("Home names a new answer and leads to it, and says nothing while Help is hidden", async () => {
  help.talks = [talk({ unread: 1 })]
  help.unread = 1
  app = await openPage("/", Home)
  await says(t("home.needs.help.title"))
  await click(await button(t("home.needs.help.action")))
  expect(at()).toBe(`/help?ticket=${T1}`)
  app.unmount()
  help.shown = false
  app = await openPage("/", Home)
  await says(t("overview.widgets.title"))
  expect(has(t("home.needs.help.title"))).toBe(false)
})

test("the payment page leads to the two letters that are always possible", async () => {
  help.shown = false
  help.topics = IDS.map((id) =>
    id === "payment" || id === "security" ? { id, mayWrite: true } : { id, mayWrite: false, why: "mode" },
  )
  app = await openPage("/support", Support)
  await click(await button(t("support.trouble.payment")))
  expect(at()).toBe("/help?topic=payment")
})
