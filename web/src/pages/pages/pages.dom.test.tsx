import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import { click, mount, settle, until, type Mounted } from "../../testing/dom"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { ROUTES } = await import("../../routes")
const { match, useLocation } = await import("../../lib/router")
const { StatusProvider } = await import("../../shell/status")
const { t } = await import("../../i18n")
const { default: Page } = await import("./index")
const { MotionGlobalConfig } = await import("motion/react")
MotionGlobalConfig.skipAnimations = true

const routes = ROUTES.filter((r) => r.section === "pages")

function Here() {
  const location = useLocation()
  const found = routes.map((r) => match(r.path, location)).find((m) => m !== null)
  return <StatusProvider>{found ? <Page match={found} /> : null}</StatusProvider>
}

const HOUR = 3600
const now = Math.floor(Date.now() / 1000)
const vote = { name: "vote", needs: ["db"], hosts: [] as string[], mutates: true, sends: false }
const shared = {
  name: "poll",
  title: "Which day?",
  description: "Friends pick a day",
  version: "v1",
  built: now - HOUR,
  shared: [] as string[],
  functions: [vote],
  accepted: [] as (typeof vote)[],
  acceptedUnasked: [] as string[],
  newNeeds: [] as string[],
  newHosts: [],
  newMutates: [],
  ask: false,
  newFunctions: [],
  unasked: [],
  newUnasked: [],
  secretFields: false,
  newSecret: false,
  previewed: false,
  changed: false,
  cannotSend: false,
  links: [] as unknown[],
}
type Shared = typeof shared & { published?: number; waiting?: string }
const readable = {
  id: "pl_1",
  kind: "readable",
  url: "https://pages.example/poll",
  created: now - HOUR,
  ended: false,
}
const live: Shared = { ...shared, previewed: true, published: now - HOUR, accepted: [vote], links: [readable] }

let pages: Shared[] = []
let address: string | undefined
let own: unknown[] = []
let replies: Record<string, { status: number; body: unknown }> = {}
let calls: { method: string; path: string; body: unknown }[] = []
let app: Mounted | undefined
const realFetch = globalThis.fetch
const realMatch = window.matchMedia
const realOpen = window.open

const narrow = () => {
  window.matchMedia = ((query: string) => ({
    matches: query.includes("47.99rem"),
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  })) as unknown as typeof window.matchMedia
}

beforeEach(() => {
  pages = [{ ...shared }]
  address = "https://pages.example"
  own = []
  replies = {}
  calls = []
  window.open = (() => ({ opener: null, location: { replace: () => undefined }, close: () => undefined })) as never
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const { pathname } = new URL(input instanceof Request ? input.url : String(input), "http://localhost")
    const method = init?.method ?? "GET"
    const text = typeof init?.body === "string" ? init.body : ""
    if (method !== "GET") calls.push({ method, path: pathname, body: text ? JSON.parse(text) : undefined })
    const said = replies[`${method} ${pathname}`]
    const known: Record<string, unknown> = {
      "GET /api/v1/shared-pages": { address, pages },
      "GET /api/v1/pages": own,
      "GET /api/v1/tunnel": { state: "off" },
    }
    const found = said?.body ?? known[`${method} ${pathname}`]
    await settle()
    return new Response(JSON.stringify(found ?? { detail: "not here" }), {
      status: said?.status ?? (found ? 200 : 404),
      headers: { "Content-Type": "application/json" },
    })
  }) as typeof fetch
})

afterEach(() => {
  app?.unmount()
  app = undefined
  globalThis.fetch = realFetch
  window.matchMedia = realMatch
  window.open = realOpen
})

const open = (path: string) => {
  history.replaceState(null, "", path)
  app = mount(<Here />)
}
const says = (text: string) => until(() => document.body.textContent?.includes(text), text)
const buttons = (name: string) =>
  [...document.querySelectorAll<HTMLButtonElement>("button")].filter(
    (b) => !b.closest("[inert]") && (b.textContent?.trim() === name || b.getAttribute("aria-label") === name),
  )
const button = (name: string) => until(() => buttons(name)[0], `the button ${name}`)
const enabled = (name: string) => until(() => buttons(name).find((b) => !b.disabled), `${name} can be pressed`)
const call = (method: string, path: string) =>
  until(() => calls.find((c) => c.method === method && c.path === path), `${method} ${path}`)

test("Your pages and Shared are two addresses of one section", async () => {
  own = [{ skill: "home", name: "bills", title: "Bills", version: "v1" }]
  open("/pages")
  await says("Bills")
  await click(await button(t("pages.tabs.shared")))
  await until(() => location.pathname === "/shared-pages", "the address of Shared")
  await says("Which day?")
  await click(await button(t("pages.tabs.own")))
  await until(() => location.pathname === "/pages", "the address of Your pages")
})

test("a page goes online only after a look, a link and the warning", async () => {
  open("/shared-pages/poll/share")
  await says(t("pages.shared.look.title"))
  expect((await button(t("pages.shared.flow.continue"))).disabled).toBe(true)
  replies["POST /api/v1/shared-pages/poll/preview"] = { status: 200, body: { url: "https://pages.example/p" } }
  await click(await button(t("pages.shared.look.open")))
  await call("POST", "/api/v1/shared-pages/poll/preview")
  await settle()
  pages = [{ ...shared, previewed: true }]
  window.dispatchEvent(new Event("focus"))
  await enabled(t("pages.shared.flow.continue"))
  await click(await button(t("pages.shared.flow.continue")))
  await says(t("pages.shared.link.question"))
  await click(await button(t("pages.shared.flow.continue")))
  await says(t("ui.publishWarning.title"))
  expect(document.body.textContent).toContain(t("pages.shared.warning.server"))
  expect((await button(t("pages.shared.publish"))).disabled).toBe(true)
  const agree = document.querySelector("[role=checkbox]")
  if (!agree) throw new Error("no box to accept the risk")
  await click(agree)
  const link = { id: "pl_2", kind: "secret", url: "https://pages.example/s/abc", created: now, ended: false }
  replies["POST /api/v1/shared-pages/poll/publish"] = {
    status: 200,
    body: { page: { ...live, links: [link] }, link },
  }
  await enabled(t("pages.shared.publish"))
  pages = [{ ...live, links: [{ ...link, url: undefined }] }]
  await click(await button(t("pages.shared.publish")))
  const sent = await call("POST", "/api/v1/shared-pages/poll/publish")
  expect(sent.body).toEqual({ version: "v1", understood: true, ask: false, link: { kind: "secret", days: 7 } })
  await says("https://pages.example/s/abc")
  await says(t("pages.shared.done.once"))
  await click(await button(t("pages.shared.done.close")))
  await until(() => location.pathname === "/shared-pages/poll", "the page itself")
})

test("the warning names every address the page opens", async () => {
  const hosts = ["a", "b", "c", "d", "e"].map((name) => `${name}.example.net`)
  pages = [{ ...shared, previewed: true, functions: [{ ...vote, hosts }] }]
  open("/shared-pages/poll/share")
  await enabled(t("pages.shared.flow.continue"))
  await click(await button(t("pages.shared.flow.continue")))
  await says(t("pages.shared.link.question"))
  await click(await button(t("pages.shared.flow.continue")))
  await says(t("ui.publishWarning.title"))
  expect(hosts.filter((host) => !document.body.textContent?.includes(host))).toEqual([])
})

test("a version that changed on the way has to be seen again", async () => {
  pages = [{ ...shared, version: "v7", previewed: true }]
  open("/shared-pages/poll/share")
  await enabled(t("pages.shared.flow.continue"))
  await click(await button(t("pages.shared.flow.continue")))
  await says(t("pages.shared.link.question"))
  await click(await button(t("pages.shared.flow.continue")))
  await says(t("ui.publishWarning.title"))
  await click(document.querySelector("[role=checkbox]") as Element)
  await enabled(t("pages.shared.publish"))
  replies["POST /api/v1/shared-pages/poll/publish"] = {
    status: 409,
    body: { status: 409, detail: "changed", code: "changed" },
  }
  pages = [{ ...shared, version: "v8" }]
  await click(await button(t("pages.shared.publish")))
  await says(t("pages.shared.look.movedTitle"))
  await until(() => buttons(t("pages.shared.flow.continue"))[0]?.disabled, "no way on before another look")
})

test("a narrow window counts the steps in the page", async () => {
  narrow()
  open("/shared-pages/poll/share")
  await says(t("pages.shared.flow.stepName", { step: 1, title: "Which day?" }))
})

test("without an address for pages nothing can be shared", async () => {
  address = undefined
  open("/shared-pages/poll/share")
  await says(t("pages.shared.address.title"))
})

test("where a link is shared the panel says that it opens on this computer only", async () => {
  address = "http://pages.localhost:8081"
  pages = [{ ...live, waiting: undefined }]
  open("/shared-pages")
  await says(t("pages.shared.here.about"))
  await click(await button("Which day?"))
  await until(() => location.pathname === "/shared-pages/poll", "the page")
  await says(t("pages.shared.here.title"))
  await click(await button(t("pages.shared.newLink")))
  await says(t("pages.shared.form.secret"))
  expect(document.querySelector("[role=dialog]")?.textContent).toContain(t("pages.shared.here.title"))
  await click(await button(t("common.action.cancel")))
  await click(await button(t("pages.shared.here.open")))
  await until(() => location.pathname === "/settings/address", "the settings of the address")
})

test("new rights are looked at and accepted before they go online", async () => {
  pages = [
    { ...live, waiting: "rights", newNeeds: ["mail.send"], functions: [{ ...vote, needs: ["db", "mail.send"] }] },
  ]
  open("/shared-pages")
  await click(await button(t("pages.shared.row.decideName", { title: "Which day?" })))
  await until(() => location.pathname === "/shared-pages/poll/review", "the review")
  await says(t("pages.shared.right.mail"))
  expect((await button(t("pages.shared.review.allow"))).disabled).toBe(true)
  await click(document.querySelector("[role=checkbox]") as Element)
  replies["POST /api/v1/shared-pages/poll/publish"] = { status: 200, body: { page: live } }
  await enabled(t("pages.shared.review.allow"))
  await click(await button(t("pages.shared.review.allow")))
  const sent = await call("POST", "/api/v1/shared-pages/poll/publish")
  expect(sent.body).toEqual({ version: "v1", understood: true })
  await until(() => location.pathname === "/shared-pages/poll", "the page itself")
})

test("Ask me before each update is off at first and can be set", async () => {
  pages = [live]
  open("/shared-pages/poll")
  const box = await until(() => document.querySelector("[role=switch]"), "the switch")
  expect(box.getAttribute("aria-checked")).toBe("false")
  replies["PUT /api/v1/shared-pages/poll/updates"] = { status: 200, body: { ...live, ask: true } }
  await click(box)
  const sent = await until(() => calls.find((c) => c.path.startsWith("/api/v1/shared-pages/poll/")), "the change")
  expect(sent.body).toEqual({ ask: true })
})

test("a shared page tells what visitors can do now, not what the waiting version would do", async () => {
  pages = [{ ...live, ask: true, waiting: "update", functions: [], accepted: [{ ...vote, needs: ["mail.send"] }] }]
  open("/shared-pages/poll")
  await says(t("pages.shared.waiting.update"))
  await says(t("pages.shared.right.mail"))
})

test("a new version forgets that an older preview was opened", async () => {
  open("/shared-pages/poll/share")
  replies["POST /api/v1/shared-pages/poll/preview"] = { status: 200, body: { url: "https://pages.example/p/abc" } }
  await click(await button(t("pages.shared.look.open")))
  await button(t("pages.shared.look.again"))
  pages = [{ ...shared, version: "v2" }]
  window.dispatchEvent(new Event("focus"))
  await says(t("pages.shared.look.movedTitle"))
  await button(t("pages.shared.look.open"))
})

test("ending a link asks first, and the focus returns when the owner keeps it", async () => {
  pages = [live]
  open("/shared-pages/poll")
  const end = await button(t("pages.shared.link.endName", { link: "pages.example/poll" }))
  await click(end)
  await says(t("pages.shared.end.last"))
  await click(await button(t("common.action.cancel")))
  await until(() => document.activeElement === end, "the focus back on the link")
  expect(calls).toEqual([])
  await click(end)
  await click(await button(t("pages.shared.end.confirm")))
  const sent = await until(() => calls[0], "the end of the link")
  expect(sent.path).toBe("/api/v1/shared-pages/poll/links/pl_1")
})

test("a page that is gone says so", async () => {
  open("/shared-pages/other")
  await says(t("pages.shared.gone.title"))
})

test("a page that waits for nothing has nothing to review", async () => {
  pages = [live]
  open("/shared-pages/poll/review")
  await says(t("pages.shared.review.none"))
})
