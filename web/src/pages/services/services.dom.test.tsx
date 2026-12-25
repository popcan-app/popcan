import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import { click, mount, settle, until, type Mounted } from "../../testing/dom"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { ROUTES } = await import("../../routes")
const { match, useLocation } = await import("../../lib/router")
const { StatusProvider } = await import("../../shell/status")
const { t } = await import("../../i18n")
const { default: Settings } = await import("../settings/index")
const { MotionGlobalConfig } = await import("motion/react")
MotionGlobalConfig.skipAnimations = true

const routes = ROUTES.filter((r) => r.section === "settings")

function Here() {
  const location = useLocation()
  const found = routes.map((r) => match(r.path, location)).find((m) => m !== null)
  return <StatusProvider>{found ? <Settings match={found} /> : null}</StatusProvider>
}

const LIST = "/settings/agents/services"
const now = Math.floor(Date.now() / 1000)
const rights = { hosts: [], needs: [], risk: [], mutates: false }
const events = {
  name: "calendar_list",
  ready: "calendar_list",
  description: "See events",
  input: { properties: {} },
  fixed: { calendar: "Work" },
  mutates: false,
  new: [] as string[],
  reads: ["events"],
  rights,
  sends: [] as string[],
  state: "ready",
}
const work = {
  name: "work",
  title: "Work calendar",
  description: "Only the calendar Work",
  path: "/mcp/work",
  enabled: true,
  callsToday: 9,
  keys: [{ id: "k1", name: "Office", created: now, lapses: now + 9_000_000 }],
  limits: { perMinute: 60, perDay: 2000, sendsPerDay: 20 },
  readsAndSends: false,
  schedules: [],
  tools: [events],
  updated: now,
}
const trains = {
  ...work,
  name: "trains",
  title: "Trains",
  path: "/mcp/trains",
  file: "services/trains",
  keys: [],
  tools: [{ ...events, name: "departures", ready: undefined, function: "trains#departures", fixed: undefined }],
}
const ready = [
  { name: "calendar_list", description: "", fixes: ["calendar"], input: {}, mutates: false },
  { name: "mail_search", description: "", fixes: ["mailbox", "query"], input: {}, mutates: false },
  { name: "mail_send", description: "", fixes: ["mailbox", "subject", "to"], input: {}, mutates: true },
]

let known: Record<string, unknown> = {}
let calls: { method: string; path: string; body: unknown }[] = []
let app: Mounted | undefined
const realFetch = globalThis.fetch
const realMedia = window.matchMedia

beforeEach(() => {
  calls = []
  known = {
    "GET /api/v1/settings": [
      { key: "server.origin", value: "https://lab.example.net", kind: "string", group: "x", isSet: true },
    ],
    "GET /api/v1/mcp-services": [work, trains],
    "GET /api/v1/mcp-services/drafts": [],
    "GET /api/v1/mcp-services/ready-tools": ready,
    "GET /api/v1/skills-applies": [],
    "GET /api/v1/mail/accounts": { items: [] },
    "GET /api/v1/calendar-sources": { sources: [], syncAvailable: false },
  }
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const { pathname } = new URL(input instanceof Request ? input.url : String(input), "http://localhost")
    const method = init?.method ?? "GET"
    const text = typeof init?.body === "string" ? init.body : ""
    if (method !== "GET") calls.push({ method, path: pathname, body: text ? JSON.parse(text) : undefined })
    const found = known[`${method} ${pathname}`]
    await settle()
    return new Response(JSON.stringify(found ?? { detail: "not here" }), {
      status: found ? 200 : 404,
      headers: { "Content-Type": "application/json" },
    })
  }) as typeof fetch
})

afterEach(() => {
  app?.unmount()
  app = undefined
  globalThis.fetch = realFetch
  window.matchMedia = realMedia
})

const open = (path: string, narrow = false) => {
  window.matchMedia = ((query: string) => ({
    matches: narrow && query.includes("47.99rem"),
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  })) as unknown as typeof window.matchMedia
  history.replaceState(null, "", path)
  app = mount(<Here />)
}
const says = (text: string) => until(() => document.body.textContent?.includes(text), text)
const button = (name: string) =>
  until(
    () =>
      [...document.querySelectorAll<HTMLButtonElement>("button")].find(
        (b) => !b.closest("[inert]") && (b.textContent?.trim() === name || b.getAttribute("aria-label") === name),
      ),
    `the button ${name}`,
  )
const holding = (text: string) =>
  until(
    () => [...document.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent?.includes(text)),
    `the row ${text}`,
  )
const call = (method: string, path: string) =>
  until(() => calls.find((c) => c.method === method && c.path === path), `${method} ${path}`)
async function type(field: HTMLInputElement, text: string) {
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(field, text)
  field.dispatchEvent(new Event("input", { bubbles: true }))
  await settle()
}
const input = (selector = "input") =>
  until(() => document.querySelector<HTMLInputElement>(selector), `the field ${selector}`)

test("the list opens a service, and the way back leads to the list", async () => {
  open(LIST)
  await click(await holding("Work calendar"))
  await until(() => location.pathname === `${LIST}/work`, "the address of the service")
  await says("https://lab.example.net/mcp/work")
  expect(document.body.textContent).toContain(t("services.row.fixed", { name: "Calendar", value: "Work" }))
  await click(await button(t("services.back")))
  await until(() => location.pathname === LIST, "the list")
})

test("without a service the page says what one is for", async () => {
  known["GET /api/v1/mcp-services"] = []
  open(LIST)
  await says(t("services.empty.title"))
})

test("a list that did not come can be asked for again", async () => {
  delete known["GET /api/v1/mcp-services"]
  open(LIST)
  await says(t("services.failed.title"))
})

test("a service is put together from Popcan's own tools", async () => {
  open(`${LIST}/~build`)
  await click(await button(t("services.build.create")))
  await says(t("services.build.error.name"))
  await says(t("services.build.error.none"))
  await type(await input("form input:not([type=search]):not([type=checkbox])"), "Work")
  await says(t("services.build.error.taken"))
  await type(await input("form input:not([type=search]):not([type=checkbox])"), "Mail helper")
  const boxes = document.querySelectorAll("[role=checkbox]")
  await click(boxes[1] as Element)
  await click(boxes[2] as Element)
  await says(t("services.build.risk", { reads: t("services.read.mail") }))
  known["POST /api/v1/mcp-services"] = { ...work, name: "mail-helper", title: "Mail helper" }
  known["GET /api/v1/mcp-services"] = [work, { ...work, name: "mail-helper", title: "Mail helper" }]
  await click(await button(t("services.build.create")))
  const sent = await call("POST", "/api/v1/mcp-services")
  expect(sent.body).toEqual({
    name: "mail-helper",
    title: "Mail helper",
    tools: [
      { name: "mail_search", ready: "mail_search" },
      { name: "mail_send", ready: "mail_send" },
    ],
  })
  await until(() => location.pathname === `${LIST}/mail-helper`, "the new service")
})

test("a key is shown once, and closing without a copy warns first", async () => {
  open(`${LIST}/work`)
  await click(await button(t("services.keys.new")))
  await type(await input("[role=dialog] input"), "Laptop")
  known["POST /api/v1/mcp-services/work/keys"] = { id: "k2", name: "Laptop", key: "pck_sample", created: now }
  await click(await button(t("services.key.create")))
  await says("pck_sample")
  await click(await button(t("services.done")))
  await says(t("services.key.warn"))
  await click(await button(t("services.key.anyway")))
  await until(() => !document.querySelector("[role=dialog]"), "the dialog to close")
  expect(document.body.textContent).not.toContain("pck_sample")
})

test("taking a key back asks first", async () => {
  open(`${LIST}/work`)
  await click(await button(t("services.keys.takeName", { name: "Office" })))
  await says(t("services.take.about"))
  expect(calls).toEqual([])
  const last = await until(
    () => [...document.querySelectorAll<HTMLButtonElement>("[role=alertdialog] button")].at(-1),
    "the answer",
  )
  await click(last)
  await call("DELETE", "/api/v1/mcp-services/work/keys/k1")
})

test("switching a service from code off sends no tools", async () => {
  open(`${LIST}/trains`)
  await click(await until(() => document.querySelector("[role=switch]"), "the switch"))
  const sent = await call("PUT", "/api/v1/mcp-services/trains")
  expect(sent.body).toMatchObject({ enabled: false, tools: [] })
})

test("a failed check offers a repair and says what it means", async () => {
  known["GET /api/v1/mcp-services"] = [
    {
      ...trains,
      check: { tool: "departures", ok: false, class: "answer", at: now, next: now + 86400, repairing: false },
    },
  ]
  open(`${LIST}/trains`, true)
  await says(t("services.fail.title", { title: "Trains" }))
  await button(t("services.fail.ask"))
  await click(await button(t("services.fail.what")))
  await says(t("services.broken.answer"))
})

test("a check that needs the owner leads to its own request", async () => {
  known["GET /api/v1/mcp-services"] = [
    {
      ...trains,
      check: { tool: "departures", ok: false, class: "owner", at: now, next: now, repairing: false, request: "ask:a1" },
    },
  ]
  open(`${LIST}/trains`)
  await click(await button(t("services.upkeep.request")))
  await until(() => location.pathname === "/inbox/ask%3Aa1", "the request")
})

test("new rights of a skill's function are allowed on the service", async () => {
  const asks = { ...rights, mutates: true, risk: ["pays"] }
  const tool = {
    ...events,
    name: "tickets",
    ready: undefined,
    function: "tickets#buy",
    fixed: undefined,
    state: "waiting",
    new: ["pays", "mutates"],
    asks,
  }
  known["GET /api/v1/mcp-services"] = [{ ...work, tools: [events, tool] }]
  open(`${LIST}/work`)
  await says(t("services.wait.tool", { name: "tickets" }))
  await says(t("services.may.pays"))
  await click(await button(t("services.draft.allow")))
  const sent = await call("PUT", "/api/v1/mcp-services/work")
  expect((sent.body as { tools: { name: string; rights: object }[] }).tools).toMatchObject([
    { name: "calendar_list" },
    { name: "tickets", rights: asks },
  ])
})

test("a new version says what it wants and is allowed or left", async () => {
  known["GET /api/v1/skills-applies"] = [
    {
      id: "ap_1",
      slug: "trains",
      status: "pending",
      kind: "proposal",
      added: [{ name: "calendar.read", skill: "trains" }],
      kept: [],
      modules: ["trains"],
      paths: [],
      reasons: [],
      actor: "a",
      caller: "b",
      createdAt: now,
      toTree: "t",
    },
  ]
  known["POST /api/v1/skills-applies/ap_1/take"] = {}
  open(`${LIST}/trains`)
  await says(t("skillsp.need.calendarRead"))
  await click(await button(t("services.draft.take")))
  await call("POST", "/api/v1/skills-applies/ap_1/take")
  await says(t("services.wait.taken"))
})

test("the first version of a service waits until the owner allows it", async () => {
  known["GET /api/v1/mcp-services/drafts"] = [
    { name: "bins", title: "Bin days", state: "review", updated: now, description: "Which bin goes out" },
  ]
  const none = { added: [], removed: [], unchanged: [] }
  known["GET /api/v1/skills/bins/review"] = {
    slug: "bins",
    treeHash: "t1",
    reviewHash: "r1",
    commits: [],
    files: [],
    declared: none,
    hosts: none,
    needs: none,
    missed: [],
    problems: [],
    functions: [{ name: "next", hosts: { ...none, added: ["city.example"] }, needs: { ...none, added: ["net"] } }],
  }
  known["POST /api/v1/skills/bins/approve"] = {}
  open(LIST)
  await click(await holding("Bin days"))
  await until(() => location.pathname === `${LIST}/~draft-bins`, "the draft")
  await says(t("skillsp.need.host", { host: "city.example" }))
  await click(await button(t("services.draft.allow")))
  const sent = await call("POST", "/api/v1/skills/bins/approve")
  expect(sent.body).toEqual({ functions: ["next"], treeHash: "t1", reviewHash: "r1" })
})

test("a service that is gone says so", async () => {
  open(`${LIST}/other`)
  await says(t("services.gone.title"))
})
