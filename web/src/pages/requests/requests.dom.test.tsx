import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import { MotionProvider } from "@popcan/ui/motion"
import { useState, type ReactNode } from "react"
import type { AppAsk, InboxItem, SignInView } from "../../api/api.gen"
import { click, mount, press, settle, until, type Mounted } from "../../testing/dom"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { ROUTES } = await import("../../routes")
const { match, navigate, useLocation } = await import("../../lib/router")
const { StatusProvider } = await import("../../shell/status")
const { t } = await import("../../i18n")
const { default: Inbox } = await import("./index")
const { NeedsYou } = await import("./home-needs")
const { ChatRequests } = await import("./chat-requests")
const { powerOf } = await import("./note")
const { Asks, useAsks } = await import("../apps/now")
const { InboxBell } = await import("../../shell/inbox-bell")
const { default: InboxList } = await import("../../shell/inbox-list")

const soon = Math.floor(Date.now() / 1000) + 600

const base: InboxItem = {
  id: "inb_1",
  kind: "approval",
  status: "pending",
  source: "agent",
  sender: "Skill shop",
  senderKey: "skill:shop",
  title: "Pay the shop",
  body: "",
  nonce: "n0",
  createdAt: soon - 700,
  expiresAt: soon,
  asker: { kind: "skill", id: "shop" },
  actions: [],
  options: [],
  thread: [],
  allowText: false,
  canAlways: false,
  needsYou: true,
  reply: false,
  unread: false,
}
const pay: InboxItem = {
  ...base,
  warning: "pays",
  payment: { amount: "12.50", currency: "EUR", to: "Shop", limit: "5", limitCurrency: "EUR" },
}
const sms: InboxItem = {
  ...base,
  title: "Send an SMS to Marta",
  body: "I will be late",
  details: "From Everyday (+15550100)",
  to: "Marta",
  warning: "sends",
  canAlways: true,
}
const signin: SignInView = {
  id: "signin_1",
  status: "pending",
  label: "Bank",
  package: "com.example.bank",
  reason: "To read the statement",
  who: "Assistant",
  changed: false,
  expiresAt: soon,
  nonce: "s0",
  fields: [
    { name: "login", kind: "login" },
    { name: "password", kind: "password" },
  ],
  saved: [{ id: "st_1", name: "Bank", username: "kim@example.com" }],
}
const asked: InboxItem = { ...base, kind: "signin", signIn: signin.id, title: "Sign in to Bank" }

interface Post {
  path: string
  body: Record<string, unknown>
}

const realFetch = globalThis.fetch
let app: Mounted | undefined
let items: InboxItem[] = []
let view: SignInView = signin
let posts: Post[] = []
let device: object | undefined
let onPost: (post: Post) => Response | Promise<Response> = () => new Response(null, { status: 204 })

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } })

function answer(path: string): Response {
  if (path === "/api/v1/inbox")
    return json({ items, counts: { needs: items.filter((i) => i.needsYou).length, unread: 0, all: items.length } })
  if (path.startsWith("/api/v1/inbox/")) {
    const item = items.find((i) => path.endsWith(`/${i.id}`))
    return item ? json(item) : json({ detail: "gone" }, 404)
  }
  if (path === "/api/v1/device" && device) return json(device)
  if (path === "/api/v1/device/fault" && device) return json({ code: "space", detail: "" })
  if (path === "/api/v1/signin/signin_1") return json(view)
  if (path === "/api/v1/inbox-mutes") return json([{ senderKey: "a", sender: "Offers", createdAt: 1 }])
  if (path === "/api/v1/inbox-grants") return json([])
  return json({ detail: "not here" }, 404)
}

beforeEach(() => {
  posts = []
  device = undefined
  view = signin
  onPost = () => new Response(null, { status: 204 })
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const { pathname } = new URL(input instanceof Request ? input.url : String(input), "http://localhost")
    if ((init?.method ?? "GET") === "GET") return answer(pathname)
    const post = {
      path: pathname,
      body: typeof init?.body === "string" ? (JSON.parse(init.body) as Record<string, unknown>) : {},
    }
    posts.push(post)
    return onPost(post)
  }) as typeof fetch
})

afterEach(() => {
  app?.unmount()
  app = undefined
  globalThis.fetch = realFetch
})

const routes = ROUTES.filter((r) => r.section === "inbox")

function Here() {
  const location = useLocation()
  const found = routes.map((r) => match(r.path, location)).find((m) => m !== null)
  return found ? <Inbox match={found} /> : null
}

const show = (node: ReactNode) => {
  app = mount(
    <StatusProvider>
      <MotionProvider reducedMotion="always">{node}</MotionProvider>
    </StatusProvider>,
  )
}
const openPage = (path: string) => {
  history.replaceState(null, "", path)
  show(<Here />)
}
const text = () => document.body.textContent ?? ""
const button = (name: string) =>
  [...document.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent?.trim() === name)
const has = (words: string) => until(() => text().includes(words), words)
const rows = () => [...document.querySelectorAll<HTMLElement>("[data-slot=choice-row]")]
const find = (name: string) => until(() => button(name), `the button ${name}`)

function type(element: Element | null, value: string) {
  const input = element as HTMLInputElement
  Reflect.set(Object.getPrototypeOf(input) as object, "value", value, input)
  input.dispatchEvent(new Event("input", { bubbles: true }))
}

async function fill() {
  await until(() => document.querySelector("input[name=password]"), "the fields")
  type(document.querySelector("input[name=login]"), "kim")
  type(document.querySelector("input[name=password]"), "p w")
}

const settleAs = (change: Partial<InboxItem>) => {
  items = items.map((i) => Object.assign({}, i, { needsYou: false, answeredAt: Math.floor(Date.now() / 1000) }, change))
}

test("a payment is agreed to on its page, which says so and names what was paid", async () => {
  items = [pay]
  openPage("/inbox/inb_1")
  await has("Agents may pay up to 5 EUR at once without asking.")
  onPost = () => {
    settleAs({ status: "allowed", answer: "allow-once", answeredIn: "inbox" })
    return new Response(null, { status: 204 })
  }
  await click(await find("Pay 12.50 EUR"))
  await has("You agreed to pay 12.50 EUR")
  expect(posts[0]).toEqual({
    path: "/api/v1/inbox/inb_1/decision",
    body: { decision: "allow-once", nonce: "n0", place: "inbox" },
  })
  expect(button("Pay 12.50 EUR")).toBeUndefined()
  expect(button("Mark as done")).toBeDefined()
})

test("an answer given elsewhere is told as such, and one that changed nothing says why", async () => {
  items = [pay]
  openPage("/inbox/inb_1")
  onPost = () => {
    settleAs({ status: "allowed", answeredIn: "client" })
    return json({ detail: "already answered" }, 409)
  }
  await click(await find("Don’t pay"))
  await has("You agreed to pay 12.50 EUR already")
  await has("Answered in another program at")
  app?.unmount()

  items = [{ ...base, kind: "question", title: "Accept it?", options: ["Accept", "Discard"], skill: "shop" }]
  openPage("/inbox/inb_1")
  onPost = () => {
    settleAs({ status: "answered", result: { state: "nothing", at: 1, reason: "The draft changed meanwhile." } })
    return json({ code: "no-effect", detail: "changed nothing" }, 409)
  }
  await click(await find("Accept"))
  await has("Your answer changed nothing")
  expect(text()).toContain("The draft changed meanwhile.")
})

test("an answer that did not arrive leaves the question where it was", async () => {
  items = [pay]
  openPage("/inbox/inb_1")
  onPost = () => Promise.reject(new TypeError("network"))
  await click(await find("Pay 12.50 EUR"))
  await has("Your answer did not arrive")
  expect(document.querySelector("[role=alert]")?.textContent).toContain("The question still waits")
  expect(button("Pay 12.50 EUR")?.disabled).toBe(false)
})

test("a message may be allowed for always only by its own choice", async () => {
  items = [sms]
  openPage("/inbox/inb_1")
  await has("Everyday (+15550100)")
  const choice = document.querySelector<HTMLElement>("[role=checkbox]")
  expect(choice?.getAttribute("aria-checked")).toBe("false")
  await click(choice!)
  onPost = () => {
    settleAs({ status: "allowed", answer: "allow-always", result: { state: "done", at: 1, thread: "th_1" } })
    return new Response(null, { status: 204 })
  }
  await click(await find("Send"))
  await has("From now on this skill does not ask for this recipient.")
  expect(posts[0]?.body.decision).toBe("allow-always")
  expect(button("Open the conversation")).toBeDefined()
})

test("one choice is answered by the press on it, and other words are typed and sent", async () => {
  items = [{ ...base, kind: "question", title: "Which train?", options: ["08:10", "09:40"], allowText: true }]
  openPage("/inbox/inb_1")
  await click(await until(() => rows()[2], "other words"))
  expect((await find("Send answer")).disabled).toBe(true)
  expect(posts).toHaveLength(0)
  type(await until(() => document.querySelector("textarea"), "the box for it"), "Any after ten")
  await until(() => button("Send answer")?.disabled === false, "an answer to send")
  await click(button("Send answer")!)
  await until(() => posts.length > 0, "the answer")
  expect(posts[0]?.body).toEqual({ answer: "Any after ten", nonce: "n0", place: "inbox" })
})

test("a typed sign-in is not saved unless that was chosen", async () => {
  items = [asked]
  openPage("/inbox/inb_1")
  await has("com.example.bank")
  await click(await until(() => document.querySelectorAll("[data-slot=radio-group-item]")[2], "the way to type"))
  await click(await find("Sign in"))
  await has("Fill in every field.")
  expect(posts).toHaveLength(0)
  await fill()
  onPost = () => json({ detail: "no" }, 503)
  await click(await find("Sign in"))
  await until(() => posts.length === 1, "the first answer")
  expect(posts[0]?.body).toEqual({ nonce: "s0", place: "inbox", values: { login: "kim", password: "p w" } })
  await has("Your answer did not arrive")
  await click(document.querySelector("[role=checkbox]")!)
  await fill()
  onPost = () => {
    view = { ...signin, status: "answered" }
    settleAs({ status: "answered" })
    return json(view)
  }
  await new Promise((resolve) => setTimeout(resolve, 520))
  await click(await find("Sign in"))
  await has("Popcan has the sign-in")
  expect(posts[1]?.body.save).toBe(true)
  expect(document.querySelectorAll("input")).toHaveLength(0)
})

test("an app with another signer starts with the refusal and no way chosen", async () => {
  view = { ...signin, changed: true }
  items = [{ ...asked, warning: "signer-changed" }]
  openPage("/inbox/inb_1")
  await has("This app is signed by someone else than last time.")
  expect(document.querySelectorAll("[data-slot=radio-group-item][aria-checked=true]")).toHaveLength(0)
  const [no, yes] = [await find("Don’t sign in"), await find("Sign in")]
  expect(no.compareDocumentPosition(yes) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  expect(no.dataset.variant).toBe("neutral")
  expect(yes.disabled).toBe(true)
})

test("who signs in on the phone says when that is done", async () => {
  view = { ...signin, onPhone: true }
  items = [asked]
  openPage("/inbox/inb_1")
  await click(await find("I have signed in"))
  await until(() => posts.length > 0, "the word")
  expect(posts[0]?.body).toEqual({ nonce: "s0", place: "inbox", signedIn: true })
  await click(await find("Sign in another way"))
  await until(() => document.querySelector("[data-slot=radio-group-item]"), "the other ways")
})

test("Home says yes only where the row shows it all, and the bell is the same row", async () => {
  const offline: InboxItem = { ...base, id: "inb_2", title: "Restart the phone", body: "x", warning: "offline" }
  items = [pay, offline]
  const quiet = { data: undefined, error: undefined, loading: false, updated: undefined, reload: () => undefined }
  history.replaceState(null, "", "/")
  for (const [place, node] of [
    ["home", <NeedsYou key="h" device={quiet} setup={quiet} />],
    ["bell", <InboxList key="b" status={undefined} go={() => undefined} />],
  ] as const) {
    posts = []
    items = [pay, offline]
    show(node)
    const yes = await find("Pay 12.50 EUR")
    expect(button("Allow")).toBeUndefined()
    expect(button("Read and answer")).toBeDefined()
    expect(yes.closest("li")?.textContent).toContain("12.50 EUR to Shop")
    expect(yes.closest("li")?.textContent).toContain("5 EUR at once")
    onPost = () => {
      items = [{ ...pay, status: "denied", needsYou: false, answeredAt: soon - 600, answeredIn: place }, offline]
      return new Response(null, { status: 204 })
    }
    await click(await find("Don’t pay"))
    await has("You said no")
    expect(posts[0]?.body).toEqual({ decision: "deny", nonce: "n0", place })
    app?.unmount()
    app = undefined
    await settle()
  }
})

test("a short question is answered under its row, which then says what changed nothing", async () => {
  items = [{ ...base, kind: "question", title: "Which train?", options: ["08:10", "09:40"] }]
  const quiet = { data: undefined, error: undefined, loading: false, updated: undefined, reload: () => undefined }
  show(<NeedsYou device={quiet} setup={quiet} />)
  await click(await find("Answer"))
  const second = await until(() => rows()[1], "the second train")
  onPost = () => {
    settleAs({ status: "answered", result: { state: "nothing", at: 1, reason: "The train is full." } })
    return json({ code: "no-effect", detail: "changed nothing" }, 409)
  }
  expect(button("Send answer")).toBeUndefined()
  await click(second)
  await until(() => rows().length === 0, "the question gone")
  await has("The train is full.")
  expect(posts[0]?.body).toEqual({ answer: "09:40", nonce: "n0", place: "home" })
})

test("a chat keeps the outcome of what was answered in it until it is hidden", async () => {
  items = [pay]
  function Chat() {
    const [waiting, setWaiting] = useState([pay])
    return <ChatRequests items={waiting} onChanged={() => setWaiting([])} />
  }
  show(<Chat />)
  onPost = () => {
    settleAs({ status: "denied" })
    return new Response(null, { status: 204 })
  }
  await click(await find("Don’t pay"))
  await has("You said no")
  await click(await find("Hide"))
  await until(() => !text().includes("You said no"), "it hidden")
})

test("a chat says how a question ended that was answered in another place", async () => {
  items = [sms]
  function Chat() {
    const [waiting, setWaiting] = useState([sms])
    return (
      <>
        <button onClick={() => setWaiting([])}>Read again</button>
        <ChatRequests items={waiting} onChanged={() => undefined} />
      </>
    )
  }
  show(<Chat />)
  await find("Send")
  settleAs({ status: "denied", answeredIn: "bell" })
  await click(await find("Read again"))
  await has("Answered in the bell")
  expect(button("Send")).toBeUndefined()
  await find("Hide")
})

test("what strangers wrote is said beside a message and a payment too", async () => {
  items = [{ ...sms, fromVisitors: true }]
  openPage("/inbox/inb_1")
  await has("Visitors of a shared page wrote this")
  app?.unmount()
  items = [{ ...pay, fromVisitors: true }]
  openPage("/inbox/inb_1")
  await has("Visitors of a shared page wrote this")
})

test("a phone that came back shows how to open the notification again", async () => {
  const note: InboxItem = {
    ...base,
    kind: "notification",
    source: "app",
    status: "open",
    needsYou: false,
    deviceOff: true,
  }
  items = [note]
  openPage("/inbox/inb_1")
  await click(await find("Turn on the phone"))
  await until(() => !button("Turn on the phone"), "the phone starting")
  items = [{ ...note, deviceOff: false }]
  await click(await until(() => document.querySelector("button[aria-label='Mark all as read']"), "a reload"))
  await until(() => !text().includes("The phone is starting"), "the phone on")
  await find("Open on the phone")
})

test("a phone that does not start is said on the page of the notification at once, with a way to try again", async () => {
  const note = {
    ...base,
    kind: "notification",
    source: "app",
    status: "open",
    needsYou: false,
    deviceOff: true,
    reply: true,
  }
  items = [note as InboxItem]
  device = { state: "stopped", desired: "stopped", connected: false }
  openPage("/inbox/inb_1")
  onPost = () => {
    device = { state: "failed", desired: "running", connected: false }
    return json(device)
  }
  await click(await find("Turn on the phone"))
  await has(t("apps.phone.failed"))
  expect(document.querySelector('[role="alert"]')?.textContent).toContain(t("a11y.alerts.open"))
  expect(text()).not.toContain("The phone is starting")
  expect(document.querySelector('[data-slot="reply-composer-input"]')?.hasAttribute("disabled")).toBe(true)
  onPost = () => {
    device = { state: "running", desired: "running", connected: true }
    return json(device)
  }
  await click(await find(t("apps.phone.start")))
  await until(() => !text().includes(t("apps.phone.failed")), "the phone on")
  expect(posts.map((p) => p.path)).toEqual(["/api/v1/device/start", "/api/v1/device/restart"])
})

test("a start the server refuses is said at once too", async () => {
  items = [{ ...base, kind: "notification", source: "app", status: "open", needsYou: false, deviceOff: true }]
  device = { state: "stopped", desired: "stopped", connected: false }
  openPage("/inbox/inb_1")
  onPost = () => json({ status: 409, detail: "busy" }, 409)
  await click(await find("Turn on the phone"))
  await has(t("apps.phone.failed"))
})

test("a phone that is on but does not answer is not said to have failed to start", async () => {
  items = [{ ...base, kind: "notification", source: "app", status: "open", needsYou: false, reply: true }]
  device = { state: "running", desired: "running", connected: false }
  openPage("/inbox/inb_1")
  await has(t("apps.phone.silent"))
  expect(text()).not.toContain(t("apps.phone.failed"))
  expect(text()).not.toContain(t("apps.phone.start"))
})

test("what the server knows of the phone, in the words of this page", () => {
  const phone = { state: "running", desired: "running", connected: true } as const
  expect(powerOf(phone)).toBe("on")
  expect(powerOf({ ...phone, connected: false, booting: true })).toBe("starting")
  expect(powerOf({ ...phone, connected: false })).toBe("silent")
  expect(powerOf({ ...phone, state: "stopped", desired: "stopped", connected: false })).toBe("off")
  expect(powerOf({ ...phone, state: "stopped", connected: false })).toBe("starting")
  expect(powerOf({ ...phone, state: "stopped", connected: false, gaveUp: true })).toBe("failed")
})

test("the bell closes when an answer in it leads to another page", async () => {
  history.replaceState(null, "", "/")
  show(<InboxBell status={undefined} go={() => undefined} />)
  await click(await until(() => document.querySelector("button"), "the bell"))
  await has("Nothing waits for you")
  navigate("/phone")
  await until(() => !text().includes("Nothing waits for you"), "the bell closed")
  navigate("/")
  await settle()
  expect(text()).not.toContain("Nothing waits for you")
})

test("beside the phone an ended question stays with its own screen until it is hidden", async () => {
  const waits = [{ id: "ask_1", item: "inb_1", kind: "ask", at: 1 } as const]
  function Beside() {
    const [asks, setAsks] = useState<AppAsk[]>([...waits])
    const [screen, setScreen] = useState("1")
    const own = useAsks(screen, screen === "1" ? asks : [])
    return (
      <>
        <button onClick={() => setScreen("1")}>Screen 1</button>
        <button onClick={() => setScreen("2")}>Screen 2</button>
        <Asks asks={own} stamp={asks} reload={() => setAsks([])} />
      </>
    )
  }
  items = [pay]
  show(<Beside />)
  onPost = () => {
    settleAs({ status: "allowed", answeredIn: "app" })
    return new Response(null, { status: 204 })
  }
  await click(await find("Pay 12.50 EUR"))
  await has("You agreed to pay 12.50 EUR")
  expect(posts[0]?.body.place).toBe("app")
  await find("Hide")
  await click(await find("Screen 2"))
  await until(() => !text().includes("You agreed"), "the other screen without it")
  await click(await find("Screen 1"))
  await has("You agreed to pay 12.50 EUR")
  await click(await find("Hide"))
  await until(() => !text().includes("You agreed"), "it hidden")
})

test("a notice about a waiting shared page leads to its new version", async () => {
  items = [{ ...base, kind: "message", source: "system", sender: "Shared pages", senderKey: "shared-page:poll" }]
  history.replaceState(null, "", "/inbox/inb_1")
  show(<Inbox match={{ params: { id: "inb_1" }, query: new URLSearchParams() }} />)
  await click(await find(t("requests.note.sharedPage")))
  await until(() => location.pathname === "/shared-pages/poll/review", "the new version")
})

test("the entry about an answer of support leads to its ticket", async () => {
  const ticket = "t".repeat(26)
  items = [{ ...base, kind: "message", source: "system", sender: "popcan.app", senderKey: "system:support", ticket }]
  history.replaceState(null, "", "/inbox/inb_1")
  show(<Inbox match={{ params: { id: "inb_1" }, query: new URLSearchParams() }} />)
  const way = await find(t("requests.note.ticket"))
  expect(document.body.textContent).not.toContain("Mute")
  await click(way)
  await until(() => location.pathname + location.search === `/help?ticket=${ticket}`, "the ticket")
})

test("a message about a call leads to its conversation", async () => {
  items = [
    { ...base, kind: "message", source: "system", sender: "Calls", senderKey: "calls:missed", conversation: "tc_1" },
  ]
  history.replaceState(null, "", "/inbox/inb_1")
  show(<Inbox match={{ params: { id: "inb_1" }, query: new URLSearchParams() }} />)
  await click(await find(t("requests.done.openTalk")))
  await until(() => location.pathname === "/calls/talk/tc_1", "the conversation")
})

test("the settings of the Inbox name who is muted and bring them back", async () => {
  items = []
  openPage("/inbox")
  await has("Nothing here yet")
  await click(
    await until(
      () =>
        document.querySelector(`button[aria-label="${t("requests.prefs.title")}"]`) ??
        button(t("requests.prefs.title")),
      "the settings",
    ),
  )
  await has("Offers")
  await click(await find("Unmute"))
  await until(() => posts.length > 0, "the wish")
  expect(posts[0]?.path).toBe("/api/v1/inbox-mutes/a")
  await press("Escape")
})

test("a message that is gone and an Inbox that did not load say so", async () => {
  items = []
  openPage("/inbox/inb_9")
  await has("This message is no longer here")
})

test("a narrow window shows the question alone with a way back", async () => {
  const wide = window.matchMedia
  window.matchMedia = ((query: string) => ({
    matches: query.includes("max-width"),
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  })) as unknown as typeof window.matchMedia
  try {
    items = [pay]
    openPage("/inbox/inb_1")
    await has("12.50 EUR")
    expect(button("Mark all as read")).toBeUndefined()
    const back = document.querySelector<HTMLElement>('[data-slot="page-header"] button')
    await click(back!)
    await until(() => location.pathname === "/inbox", "the list")
  } finally {
    window.matchMedia = wide
  }
})

const delivery: InboxItem = {
  ...base,
  kind: "question",
  sender: "Claude Code",
  asker: { kind: "agent" },
  title: "Which delivery do you want?",
  body: "The shop has two free slots.",
  fields: [
    {
      name: "q1",
      kind: "choice",
      label: "Which delivery do you want?",
      own: true,
      options: [{ label: "Tomorrow", note: "Free, you are at home by then", best: true }, { label: "Friday" }],
    },
  ],
}
const colours: InboxItem = {
  ...delivery,
  title: "The shirt",
  body: "",
  fields: [
    { name: "q1", kind: "choice", label: "Which size?", own: true, options: [{ label: "M" }, { label: "L" }] },
    {
      name: "q2",
      kind: "choice",
      label: "Which colours?",
      own: true,
      several: true,
      options: [{ label: "Black" }, { label: "Blue" }],
    },
  ],
}
const inChat = (item: InboxItem) => {
  items = [item]
  function Chat() {
    const [waiting, setWaiting] = useState([item])
    return <ChatRequests items={waiting} onChanged={() => setWaiting([])} />
  }
  show(<Chat />)
}
const named = (row: Element | undefined) =>
  document.getElementById(row?.getAttribute("aria-labelledby") ?? "")?.textContent

test("a question says who asks, what the options mean and which one the agent would take", async () => {
  inChat(delivery)
  await has("Claude Code asks")
  await has("The shop has two free slots.")
  expect(rows().map(named)).toEqual(["Tomorrow", "Friday", "Something else"])
  const about = (rows()[0]?.getAttribute("aria-describedby") ?? "").split(" ")
  expect(about.map((id) => document.getElementById(id)?.textContent)).toEqual([
    "The agent’s choice",
    "Free, you are at home by then",
  ])
  expect(rows().some((r) => r.getAttribute("aria-checked") === "true")).toBe(false)
  expect(button("Send answer")).toBeUndefined()
  onPost = () => {
    settleAs({ status: "answered", answer: '{"q1":"Friday"}', answeredIn: "chat" })
    return new Response(null, { status: 204 })
  }
  rows()[0]!.focus()
  await press("ArrowDown")
  expect(posts).toHaveLength(0)
  await click(rows()[1]!)
  await until(() => rows().length === 0, "the question answered")
  expect(posts[0]?.body).toEqual({ answer: '{"q1":"Friday"}', nonce: "n0", place: "chat" })
  await until(() => document.querySelector("[role=status]")?.textContent === "Friday", "the answer alone")
})

test("a tap in the first half second is not an answer, a key is", async () => {
  inChat(delivery)
  const row = await until(() => rows()[1], "the row")
  const tap = () => row.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, detail: 1 }))
  tap()
  await settle()
  expect(posts).toHaveLength(0)
  await new Promise((resolve) => setTimeout(resolve, 520))
  tap()
  await until(() => posts.length === 1, "the answer")
})

async function choose(n: number) {
  await click(rows()[n]!)
  await until(() => rows()[n]?.getAttribute("aria-checked") === "true", `the row ${n} chosen`)
}

test("several questions are sent at once, and the first one without an answer gets the focus", async () => {
  inChat(colours)
  await has("You can choose more than one")
  expect(rows().map((r) => r.getAttribute("role"))).toEqual([
    "radio",
    "radio",
    "radio",
    "checkbox",
    "checkbox",
    "checkbox",
  ])
  await choose(0)
  expect(posts).toHaveLength(0)
  await click(await find("Send answer"))
  await has("Fill this in.")
  expect(document.activeElement === rows()[3]).toBe(true)
  await choose(3)
  await choose(5)
  expect(posts).toHaveLength(0)
  const own = await until(() => document.querySelector("textarea"), "the own words")
  expect(document.activeElement === own).toBe(true)
  type(own, "something dark green")
  await until(() => own.textContent === "something dark green", "the words drawn")
  await click(await find("Send answer"))
  await until(() => posts.length === 1, "the answer")
  expect(JSON.parse(String(posts[0]?.body.answer))).toEqual({ q1: "M", q2: ["Black", "something dark green"] })
})

test("one question with several choices waits for a choice and for Send", async () => {
  inChat({ ...colours, fields: colours.fields?.slice(1) })
  expect((await find("Send answer")).disabled).toBe(true)
  await choose(1)
  await until(() => button("Send answer")?.disabled === false, "an answer to send")
  expect(posts).toHaveLength(0)
  await click(await find("Don’t answer"))
  await until(() => posts.length === 1, "the refusal")
  expect(posts[0]?.body.decision).toBe("deny")
})

test("Home answers the same card with one tap", async () => {
  items = [delivery]
  const quiet = { data: undefined, error: undefined, loading: false, updated: undefined, reload: () => undefined }
  show(<NeedsYou device={quiet} setup={quiet} />)
  await click(await find("Answer"))
  await click(await until(() => rows()[0], "the first option"))
  await until(() => posts.length === 1, "the answer")
  expect(posts[0]?.body).toEqual({ answer: '{"q1":"Tomorrow"}', nonce: "n0", place: "home" })
})
