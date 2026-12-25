import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import type { ComponentProps } from "react"
import { click, mount, settle, until, type Mounted } from "../../testing/dom"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { ROUTES } = await import("../../routes")
const { match, useLocation } = await import("../../lib/router")
const { StatusProvider } = await import("../../shell/status")
const { PhoneContext } = await import("../../shell/phone")
const { t } = await import("../../i18n")
const { default: Calls } = await import("./index")
const { default: Contacts } = await import("../contacts")

const routes = ROUTES.filter((r) => r.section === "calls" || r.section === "contacts")
const dialled: string[][] = []
const heard: string[] = []
const phone = {
  dial: (line: string, to: string) => {
    dialled.push([line, to])
    return Promise.resolve(true)
  },
  check: () => undefined,
  listen: (call: string) => heard.push(call),
  stopListening: () => undefined,
  take: (call: string) => heard.push(`take ${call}`),
  snapshot: { connected: true, calls: [], waits: [], captions: [], clockMs: 0 } as Record<string, unknown>,
}

function Here() {
  const location = useLocation()
  const found = routes.map((r) => ({ r, m: match(r.path, location) })).find(({ m }) => m !== null)
  const Page = found?.r.section === "contacts" ? Contacts : Calls
  return (
    <StatusProvider>
      <PhoneContext value={phone as unknown as ComponentProps<typeof PhoneContext>["value"]}>
        {found?.m ? <Page match={found.m} /> : null}
      </PhoneContext>
    </StatusProvider>
  )
}

const MARTA = "+15550142"
const line = {
  id: "l1",
  account: "a1",
  label: "Home",
  number: "+15550111",
  provider: "twilio",
  accent: "ok",
  caps: ["sms", "voice"],
  sms: true,
  enabled: true,
  created: 1,
  polledAt: 1,
}
const at = Math.floor(Date.now() / 1000) - 120
const text = (id: string, words: string, more: object = {}) => ({
  id,
  at,
  kind: "sms",
  sms: { direction: "in", text: words, ...more },
})
const called = (id: string, more: object = {}) => ({
  id,
  at: at + 5,
  kind: "call",
  call: {
    id,
    line: "l1",
    peer: MARTA,
    direction: "in",
    status: "completed",
    duration: 65,
    at: at + 5,
    source: "popcan",
    blocked: false,
    handledBy: "panel",
    ...more,
  },
})
const recording = { kind: "recording", seconds: 65, peaks: [0.2, 0.9], heard: true, sides: 2 }
const row = {
  id: "th_1",
  line: "l1",
  peer: MARTA,
  name: "Marta",
  unread: 1,
  blocked: false,
  lure: false,
  thread: "th_1",
}
const contact = {
  id: "p1",
  name: "Marta",
  phones: [{ label: "mobile", value: "+1 555 0142" }],
  emails: [{ value: "marta@example.com" }],
  addresses: [],
  labels: ["Friends"],
  favorite: false,
  note: "Call after noon",
  org: "Studio",
  source: "local",
  created: 1,
  updated: 1,
  version: 1,
}

type Handler = (url: URL) => unknown
let answers: Record<string, unknown>
let asked: string[]

const talk = (events: unknown[], more: object = {}) => ({
  ...row,
  unread: 0,
  events,
  messages: events.filter((e) => (e as { kind: string }).kind === "sms").length,
  calls: events.filter((e) => (e as { kind: string }).kind === "call").length,
  ...more,
})

const realFetch = globalThis.fetch
const realMedia = window.matchMedia
let app: Mounted | undefined

const refusal = (status: number, detail = "no") => new Response(JSON.stringify({ status, detail }), { status })

beforeEach(() => {
  asked = []
  dialled.length = 0
  heard.length = 0
  phone.snapshot = { connected: true, calls: [], waits: [], captions: [], clockMs: 0 }
  answers = {
    "GET /api/v1/numbers": { lines: [line], accounts: [], blocked: [], paused: false, unread: 0, threads: 1 },
    "GET /api/v1/calls/overview": {
      trunks: [],
      routes: [{ line: "l1", voice: true }],
      missed: 0,
      unheard: 0,
      toText: true,
    },
    "GET /api/v1/calls/waits": { items: [] },
    "GET /api/v1/settings": [],
    "GET /api/v1/conversations": { items: [{ ...row, event: text("m1", "See you at noon") }] },
    "GET /api/v1/conversations/th_1": talk([text("m1", "See you at noon"), called("c1", { media: recording })]),
    "PATCH /api/v1/conversations/th_1": null,
    "GET /api/v1/contacts": { items: [contact], total: 1 },
    "GET /api/v1/contacts/p1": contact,
    "GET /api/v1/contacts-duplicates": [],
    "GET /api/v1/contacts-sync": { available: false, supported: false, connected: false, enabled: false, count: 0 },
  }
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(input instanceof Request ? input.url : String(input), "http://localhost")
    const method = init?.method ?? (input instanceof Request ? input.method : "GET")
    const sent = typeof init?.body === "string" ? init.body : ""
    const key = `${method} ${url.pathname}`
    asked.push(`${key}${url.search}${sent ? ` ${sent}` : ""}`)
    const found = answers[key]
    if (found === undefined) return refusal(404, "not here")
    const body: unknown = typeof found === "function" ? (found as Handler)(url) : found
    if (body instanceof Response) return body
    return body === null
      ? new Response(null, { status: 204 })
      : new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } })
  }) as typeof fetch
})

afterEach(() => {
  app?.unmount()
  app = undefined
  globalThis.fetch = realFetch
  window.matchMedia = realMedia
})

function open(path: string, narrow = false) {
  window.matchMedia = ((query: string) => ({
    matches: narrow && query.includes("47.99rem"),
    media: query,
    addEventListener: () => {},
    removeEventListener: () => {},
  })) as unknown as typeof window.matchMedia
  history.replaceState(null, "", path)
  app = mount(<Here />)
}

const all = (selector: string) => [...document.querySelectorAll<HTMLElement>(selector)]
const label = (e: HTMLElement) => e.getAttribute("aria-label") ?? e.textContent?.trim()
const button = (name: string) => all("button, [role=menuitem], [role=radio]").find((b) => label(b) === name)
const press = async (name: string) => click(await until(() => button(name), `the button ${name}`))
const says = (words: string) => until(() => document.body.textContent?.includes(words), words)
const wasAsked = (start: string) => until(() => asked.find((a) => a.startsWith(start)), start)
const talkRow = () =>
  until(() => all("li > button").find((b) => b.textContent?.includes("Marta")), "the conversation in the list")

async function type(field: HTMLInputElement | HTMLTextAreaElement, words: string) {
  const kind = field instanceof HTMLTextAreaElement ? HTMLTextAreaElement : HTMLInputElement
  Object.getOwnPropertyDescriptor(kind.prototype, "value")!.set!.call(field, words)
  field.dispatchEvent(new Event("input", { bubbles: true }))
  await settle()
}

const field = (name: string) =>
  until(
    () =>
      all("input, textarea").find(
        (f) =>
          f.getAttribute("aria-label") === name ||
          all("label").some((l) => l.getAttribute("for") === f.id && l.textContent === name),
      ) as HTMLInputElement | undefined,
    `the field ${name}`,
  )

test("Recent and Numbers have addresses of their own", async () => {
  open("/calls")
  await talkRow()
  await press(t("inbox.calls.tabs.numbers"))
  await until(() => location.pathname === "/calls/numbers", "the address of Numbers")
  await press(t("inbox.calls.tabs.recent"))
  await until(() => location.pathname === "/calls", "the address of Recent")
})

test("a conversation opens beside the list, with messages and calls in one line of time, and is seen", async () => {
  answers["GET /api/v1/conversations/th_1"] = talk(
    [text("m1", "See you at noon"), called("c1", { media: recording })],
    {
      unread: 1,
    },
  )
  open("/calls")
  await click(await talkRow())
  await until(() => location.pathname === "/calls/talk/th_1", "its address")
  await until(() => document.querySelector("[data-slot=talk-call]"), "the call")
  const kinds = all("[data-item]").map((e) => e.getAttribute("data-item"))
  expect(kinds).toEqual(["m1", "c1"])
  expect(document.querySelector("input[type=range]")).not.toBeNull()
  expect((await talkRow()).getAttribute("aria-current")).toBe("true")
  await wasAsked('PATCH /api/v1/conversations/th_1 {"unread":false}')
})

test("a message that failed is seen by opening its conversation", async () => {
  const failed = text("m1", "On my way", { direction: "out", status: "failed" })
  answers["GET /api/v1/conversations/th_1"] = talk([failed], { unread: 0 })
  open("/calls/talk/th_1")
  await wasAsked('PATCH /api/v1/conversations/th_1 {"unread":false}')
})

test("on a narrow screen a conversation stands alone and has a way back", async () => {
  open("/calls", true)
  await click(await talkRow())
  await until(() => document.querySelector("[data-slot=talk-timeline]"), "the conversation")
  expect(all("[type=search]")).toHaveLength(0)
  expect(button(t("callsp.talk.callName", { name: "Marta" }))).toBeDefined()
  await press(t("callsp.recent.back"))
  await until(() => location.pathname === "/calls", "the list")
  await talkRow()
})

test("filters and the search are asked of the server and can be taken away", async () => {
  answers["GET /api/v1/conversations"] = (url: URL) =>
    url.searchParams.get("filter") === "missed" || url.searchParams.get("q")
      ? { items: [] }
      : { items: [{ ...row, event: text("m1", "See you at noon") }] }
  open("/calls")
  await talkRow()
  await press(t("callsp.recent.filter.missed"))
  await wasAsked("GET /api/v1/conversations?filter=missed")
  await says(t("callsp.recent.noMatch.title"))
  await press(t("callsp.recent.showAll"))
  await talkRow()
  await type(await field(t("callsp.recent.search.label")), "violin")
  await wasAsked("GET /api/v1/conversations?filter=all&q=violin")
  await says(t("callsp.recent.none.title"))
})

test("a found message opens at its place", async () => {
  open("/calls")
  await talkRow()
  await type(await field(t("callsp.recent.search.label")), "noon")
  await wasAsked("GET /api/v1/conversations?filter=all&q=noon")
  await click(await talkRow())
  await until(() => location.search === "?at=m1", "the place")
  await wasAsked("GET /api/v1/conversations/th_1?at=m1")
})

test("more of the list comes on a press, without doubles", async () => {
  answers["GET /api/v1/conversations"] = (url: URL) =>
    url.searchParams.get("cursor")
      ? {
          items: [
            { ...row, event: text("m1", "See you at noon") },
            { ...row, id: "th_2", peer: "+15550199", name: "Tomas", event: text("m2", "Hello") },
          ],
        }
      : { items: [{ ...row, event: text("m1", "See you at noon") }], next: "n1" }
  open("/calls")
  await talkRow()
  await press(t("app.loadMore"))
  await says("Tomas")
  expect(all("li > button").filter((b) => b.textContent?.includes("Marta"))).toHaveLength(1)
})

test("a reply goes out from the line of the conversation, and comes back when it did not", async () => {
  answers["POST /api/v1/numbers/send"] = () => refusal(422, "Too long")
  open("/calls/talk/th_1")
  const reply = await field(t("callsp.foot.message", { name: "Marta" }))
  await type(reply, "On my way")
  await press(t("callsp.foot.send"))
  await wasAsked(`POST /api/v1/numbers/send {"line":"l1","to":"${MARTA}","text":"On my way"}`)
  await says("Too long")
  expect((await field(t("callsp.foot.message", { name: "Marta" }))).value).toBe("On my way")
  answers["POST /api/v1/numbers/send"] = { status: "sent" }
  await press(t("callsp.foot.send"))
  await until(async () => (await field(t("callsp.foot.message", { name: "Marta" }))).value === "", "the empty field")
})

test("a message that was not sent goes again in its own place", async () => {
  answers["GET /api/v1/conversations/th_1"] = talk([text("m1", "Hello", { direction: "out", status: "failed" })])
  answers["POST /api/v1/numbers/send"] = { status: "sent" }
  open("/calls/talk/th_1")
  await press("Send again")
  await wasAsked(`POST /api/v1/numbers/send {"line":"l1","to":"${MARTA}","text":"Hello","replace":"m1"}`)
})

test("a line that cannot send says so instead of a field", async () => {
  answers["GET /api/v1/numbers"] = { lines: [{ ...line, sms: false }], accounts: [], blocked: [], paused: false }
  open("/calls/talk/th_1")
  await says(t("callsp.foot.noSms.title"))
  expect(all("textarea")).toHaveLength(0)
})

test("a blocked number is not called and can be let in again", async () => {
  answers["GET /api/v1/conversations/th_1"] = talk([text("m1", "Hi", { blocked: "blocked" })], { blocked: true })
  answers["POST /api/v1/numbers/blocked"] = null
  open("/calls/talk/th_1")
  await says(t("callsp.foot.blocked.title"))
  expect(button(t("callsp.talk.callName", { name: "Marta" }))).toBeUndefined()
  await press(t("callsp.foot.unblock"))
  await wasAsked(`POST /api/v1/numbers/blocked {"number":"${MARTA}","blocked":false}`)
})

test("deleting asks what goes, and calls stay when only messages go", async () => {
  answers["DELETE /api/v1/conversations/th_1"] = null
  answers["GET /api/v1/conversations/c1"] = { ...talk([called("c1")]), id: "c1", thread: undefined }
  open("/calls/talk/th_1")
  await press(t("callsp.talk.more", { name: "Marta" }))
  await press(t("callsp.talk.delete"))
  await says(t("callsp.delete.messagesText", { count: 1 }))
  await press(t("common.action.delete"))
  await wasAsked("DELETE /api/v1/conversations/th_1?what=messages")
  await until(() => location.pathname === "/calls/talk/c1", "what is left")
})

test("one call is deleted after a question", async () => {
  answers["DELETE /api/v1/calls/c1"] = null
  open("/calls/talk/th_1")
  const more = await until(
    () =>
      document.querySelector("[data-slot=talk-call] [data-slot=more-menu], [data-slot=talk-call] [aria-haspopup=menu]"),
    "the menu of the call",
  )
  await click(more)
  await press(t("callsp.talk.menu.deleteRecorded"))
  await says(t("callsp.delete.call"))
  expect(asked.some((a) => a.startsWith("DELETE"))).toBe(false)
  await press(t("common.action.delete"))
  await wasAsked("DELETE /api/v1/calls/c1")
})

test("a conversation that is gone says so", async () => {
  open("/calls/talk/nothing")
  await says(t("callsp.talk.gone.title"))
  await press(t("callsp.recent.back"))
  await until(() => location.pathname === "/calls", "the list")
})

test("a new call warns about costs and refuses emergency numbers", async () => {
  answers["GET /api/v1/calls/number"] = (url: URL) =>
    url.searchParams.get("to") === "112" ? { problem: "emergency" } : { cost: "premium" }
  open("/calls")
  await talkRow()
  await press(t("callsp.talk.new"))
  const to = await field(t("callsp.new.to"))
  await type(to, "112")
  await says(t("callsp.new.emergency"))
  const callButton = () => until(() => button(t("callsp.talk.call")) as HTMLButtonElement | undefined, "Call")
  expect((await callButton()).disabled).toBe(true)
  await type(to, "+19005550133")
  await says(t("callsp.new.cost.premium"))
  await press(t("callsp.talk.call"))
  expect(dialled).toEqual([["l1", "+19005550133"]])
})

test("a line for messages only is asked about emergency numbers too", async () => {
  answers["GET /api/v1/calls/overview"] = { trunks: [], routes: [], missed: 0, unheard: 0, toText: true }
  answers["GET /api/v1/calls/number"] = (url: URL) =>
    url.searchParams.get("to") === "112" ? { problem: "emergency" } : {}
  open("/calls")
  await talkRow()
  await press(t("callsp.talk.new"))
  const to = await field(t("callsp.new.to"))
  const message = () => button(t("callsp.new.message")) as HTMLButtonElement | undefined
  await type(to, "+15550133")
  await until(() => message()?.disabled === false, "a number to write to")
  await type(to, "112")
  await says(t("callsp.new.emergency"))
  expect(message()?.disabled).toBe(true)
})

test("a new message to a contact opens the conversation it already has", async () => {
  answers["GET /api/v1/calls/number"] = {}
  open("/calls")
  await talkRow()
  await press(t("callsp.talk.new"))
  const known = await until(() => all("[role=dialog] li button")[0], "the contact")
  await click(known)
  await press(t("callsp.new.message"))
  await until(() => location.pathname === "/calls/talk/th_1", "the conversation")
})

test("a first message makes a conversation", async () => {
  answers["GET /api/v1/conversations"] = { items: [] }
  answers["POST /api/v1/numbers/send"] = { status: "sent", thread: { id: "th_9" } }
  answers["GET /api/v1/contacts"] = { items: [], total: 0 }
  open("/calls?to=%2B15550177&line=l1")
  await type(await field(t("callsp.foot.message", { name: "+15550177" })), "Hello")
  await press(t("callsp.foot.send"))
  await until(() => location.pathname === "/calls/talk/th_9", "the new conversation")
})

const wait = (more: object = {}) => ({
  id: "w1",
  line: "l1",
  for: "owner",
  mode: "unknown",
  opened: Date.now() - 1000,
  until: Date.now() + 500_000,
  state: "open",
  calls: [],
  ...more,
})

test("a wait starts from the header, stands on top of the list and opens large", async () => {
  answers["POST /api/v1/calls/waits"] = () => {
    answers["GET /api/v1/calls/waits"] = { items: [wait()] }
    return wait()
  }
  open("/calls")
  await talkRow()
  await press(t("callsp.wait.action"))
  await press(t("callsp.wait.start"))
  await wasAsked('POST /api/v1/calls/waits {"line":"l1","mode":"unknown"}')
  await until(() => location.search === "?wait=w1", "the wait")
  await says(t("callsp.wait.next.unknown"))
  await until(() => document.querySelector(`ul[aria-label="${t("callsp.recent.waits")}"] button`), "its row")
  await says(line.number)
})

test("a wait asked for on Numbers begins with its line and still opens large", async () => {
  answers["GET /api/v1/numbers"] = {
    lines: [line, { ...line, id: "l2", number: "+15550122", label: "Work" }],
    accounts: [],
    blocked: [],
    paused: false,
    unread: 0,
    threads: 1,
  }
  answers["GET /api/v1/calls/overview"] = {
    trunks: [],
    routes: ["l1", "l2"].map((id) => ({ line: id, voice: true })),
    missed: 0,
    unheard: 0,
    toText: true,
  }
  answers["POST /api/v1/calls/waits"] = () => {
    const made = wait({ line: "l2" })
    answers["GET /api/v1/calls/waits"] = { items: [made] }
    return made
  }
  open("/calls?waitOn=l2")
  await press(t("callsp.wait.start"))
  await wasAsked('POST /api/v1/calls/waits {"line":"l2","mode":"unknown"}')
  await until(() => location.search === "?wait=w1", "the wait")
})

test("the owner listens to a call of a task and types the code", async () => {
  const live = {
    call: "c9",
    at: Date.now() - 4000,
    answered: true,
    given: false,
    recorded: false,
    seconds: 0,
    state: "active",
  }
  const task = wait({ for: "agent", mode: "voice", site: "RailGo", task: { title: "Book the train" }, calls: [live] })
  answers["GET /api/v1/calls/waits"] = { items: [task] }
  answers["POST /api/v1/calls/waits/w1/code"] = () => {
    answers["GET /api/v1/calls/waits"] = {
      items: [{ ...task, given: Date.now(), calls: [{ ...live, state: "ended" }] }],
    }
    return null
  }
  phone.snapshot = {
    connected: true,
    calls: [{ id: "c9", wait: "w1", state: "active", may: ["listen", "take"] }],
    waits: [],
    captions: [],
    clockMs: 0,
  }
  open("/calls?wait=w1", true)
  await press(t("callsp.dock.listen"))
  await press(t("callsp.wait.take"))
  expect(heard).toEqual(["c9", "take c9"])
  await type(await field(t("callsp.wait.code.for", { site: "RailGo" })), "12 34 56")
  await press(t("callsp.wait.code.send"))
  await wasAsked('POST /api/v1/calls/waits/w1/code {"code":"12 34 56"}')
  await says(t("callsp.wait.view.sent"))
  await press(t("callsp.wait.code.another"))
  await field(t("callsp.wait.code.for", { site: "RailGo" }))
})

test("a stranger who hung up is not said to have brought the code, and a task gets it from the owner", async () => {
  const came = { call: "c9", at: Date.now() - 4000, answered: false, given: false, recorded: false, seconds: 0 }
  answers["GET /api/v1/calls/waits"] = {
    items: [wait({ for: "agent", calls: [{ ...came, number: "+15550177", state: "ended" }] })],
  }
  open("/calls?wait=w1")
  await says(t("callsp.wait.view.maybe"))
  await says(t("callsp.wait.number.maybeTask"))
  expect(document.body.textContent).not.toContain(t("callsp.wait.view.number"))
  await until(() => document.querySelector("form input"), "the field for the code")
})

test("a wait that ran out does not ask for digits it no longer takes", async () => {
  const came = { call: "c9", at: Date.now() - 4000, answered: false, given: false, recorded: false, seconds: 0 }
  answers["GET /api/v1/calls/waits"] = {
    items: [
      wait({
        for: "agent",
        state: "over",
        until: Date.now() - 1000,
        calls: [{ ...came, number: "+15550177", state: "ended" }],
      }),
    ],
  }
  open("/calls?wait=w1")
  await says(t("callsp.wait.number.maybeOwn"))
  expect(document.body.textContent).not.toContain(t("callsp.wait.number.maybeTask"))
})

test("a wait that ran out can be opened again or put away", async () => {
  answers["GET /api/v1/calls/waits"] = { items: [wait({ state: "over", until: Date.now() - 1000 })] }
  answers["POST /api/v1/calls/waits"] = () => wait({ id: "w2" })
  open("/calls?wait=w1")
  await says(t("callsp.wait.view.none"))
  await press(t("callsp.wait.again"))
  await wasAsked('POST /api/v1/calls/waits {"again":"w1"}')
  await until(() => location.search === "?wait=w2", "the new wait")
})

test("without a line the page leads to Numbers", async () => {
  answers["GET /api/v1/numbers"] = { lines: [], accounts: [], blocked: [], paused: false }
  answers["GET /api/v1/calls/overview"] = { trunks: [], routes: [], missed: 0, unheard: 0, toText: false }
  answers["GET /api/v1/conversations"] = { items: [] }
  open("/calls", true)
  await press(t("callsp.recent.noLine.action"))
  await until(() => location.pathname === "/calls/numbers", "Numbers")
})

test("a list that did not load can be asked again", async () => {
  answers["GET /api/v1/conversations"] = () => refusal(500)
  open("/calls")
  await says(t("callsp.recent.error.title"))
  answers["GET /api/v1/conversations"] = { items: [{ ...row, event: text("m1", "Back") }] }
  await click(await until(() => document.querySelector("[data-slot=load-error] button"), "Try again"))
  await talkRow()
})

test("a contact is called and written to, shows its conversations and is deleted after a question", async () => {
  answers["DELETE /api/v1/contacts/p1"] = null
  open("/contacts?person=p1")
  await press(t("contacts.person.callValue", { number: "+1 555 0142" }))
  expect(dialled).toEqual([["l1", "+1 555 0142"]])
  for (const words of ["Call after noon", "Friends", "marta@example.com", "Studio"]) await says(words)
  await wasAsked("GET /api/v1/conversations?q=15550142&limit=50")
  await says(t("contacts.person.onLine", { line: "Home" }))
  await press(t("contacts.person.more", { name: "Marta" }))
  await press(t("contacts.person.delete"))
  await says(t("contacts.delete.text"))
  expect(asked.some((a) => a.startsWith("DELETE"))).toBe(false)
  await press(t("common.action.cancel"))
  await press(t("contacts.person.messageValue", { number: "+1 555 0142" }))
  await until(() => location.pathname === "/calls/talk/th_1", "the conversation")
})

test("a call that comes after the code was given can bring another one", async () => {
  const first = {
    call: "c8",
    at: Date.now() - 60_000,
    answered: true,
    given: true,
    recorded: false,
    seconds: 9,
    state: "ended",
  }
  const second = { ...first, call: "c9", at: Date.now() - 4000, given: false, seconds: 0, state: "active" }
  const task = wait({ for: "agent", mode: "voice", site: "RailGo", given: Date.now() - 50_000, calls: [first, second] })
  answers["GET /api/v1/calls/waits"] = { items: [task] }
  answers["POST /api/v1/calls/waits/w1/code"] = () => {
    answers["GET /api/v1/calls/waits"] = {
      items: [{ ...task, given: Date.now(), calls: [first, { ...second, given: true }] }],
    }
    return null
  }
  open("/calls?wait=w1")
  await type(await field(t("callsp.wait.code.for", { site: "RailGo" })), "777888")
  await press(t("callsp.wait.code.send"))
  await says(t("callsp.wait.view.sent"))
  await press(t("callsp.wait.code.another"))
  await field(t("callsp.wait.code.for", { site: "RailGo" }))
})

test("a conversation shown with messages only loses nothing else", async () => {
  answers["GET /api/v1/conversations/th_1"] = talk([text("m1", "Hi")])
  answers["DELETE /api/v1/conversations/th_1"] = null
  open("/calls/talk/th_1")
  await press(t("callsp.talk.more", { name: "Marta" }))
  await press(t("callsp.talk.delete"))
  await says(t("callsp.delete.onlyMessages", { count: 1 }))
  await press(t("common.action.delete"))
  await wasAsked("DELETE /api/v1/conversations/th_1?what=messages")
})

test("a change is seen on later pages of the list too", async () => {
  let gone = false
  const tomas = { ...row, id: "th_2", peer: "+15550177", name: "Tomas", unread: 0, event: text("m2", "Later") }
  answers["GET /api/v1/conversations"] = (url: URL) =>
    url.searchParams.get("cursor")
      ? { items: gone ? [] : [tomas] }
      : { items: [{ ...row, event: text("m1", "See you at noon") }], next: "n1" }
  answers["GET /api/v1/conversations/th_2"] = { ...talk([text("m2", "Later")]), ...tomas, event: undefined }
  answers["DELETE /api/v1/conversations/th_2"] = () => {
    gone = true
    return null
  }
  open("/calls")
  await talkRow()
  await press(t("app.loadMore"))
  await click(await until(() => all("li > button").find((b) => b.textContent?.includes("Tomas")), "Tomas"))
  await press(t("callsp.talk.more", { name: "Tomas" }))
  await press(t("callsp.talk.delete"))
  await press(t("common.action.delete"))
  await until(() => gone && !document.body.textContent?.includes("Tomas"), "the list without Tomas")
})

test("the filter for blocked stays in reach when there is nothing else", async () => {
  answers["GET /api/v1/conversations"] = (url: URL) =>
    url.searchParams.get("filter") === "blocked"
      ? { items: [{ ...row, blocked: true, event: text("m1", "Hi", { blocked: "blocked" }) }] }
      : { items: [] }
  open("/calls")
  await click(await until(() => button(t("callsp.recent.more")), "the filters"))
  expect(button(t("callsp.recent.showAll"))).toBeUndefined()
  await click(
    await until(
      () => all("[role=menuitemradio]").find((i) => i.textContent === t("callsp.recent.filter.blocked")),
      "Blocked",
    ),
  )
  await talkRow()
})

test("each number of a contact has its own Call, Message and Copy, from the line that is chosen", async () => {
  const two = { ...contact, phones: [...contact.phones, { label: "work", value: "+1 555 0177" }] }
  answers["GET /api/v1/contacts"] = { items: [two], total: 1 }
  answers["GET /api/v1/contacts/p1"] = two
  const work = { ...line, id: "l2", label: "Work", number: "+15550122" }
  answers["GET /api/v1/numbers"] = {
    lines: [line, work],
    accounts: [],
    blocked: [],
    paused: false,
    unread: 0,
    threads: 1,
  }
  open("/contacts?person=p1", true)
  for (const { value } of two.phones) {
    await until(() => button(t("contacts.person.callValue", { number: value })), "Call")
    expect(button(t("contacts.person.messageValue", { number: value }))).toBeDefined()
    expect(button(t("contacts.person.copy", { value }))).toBeDefined()
  }
  await until(
    () => all("[role=combobox], button").find((b) => label(b)?.startsWith(t("contacts.person.from"))),
    "Call and write from",
  )
  await press(t("contacts.person.messageValue", { number: "+1 555 0177" }))
  await until(() => location.pathname === "/calls", "the new message")
  const to = new URLSearchParams(location.search)
  expect([to.get("to"), to.get("line")]).toEqual(["+15550177", "l1"])
})
