import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import { click, mount, settle, until, type Mounted } from "../../testing/dom"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { ROUTES } = await import("../../routes")
const { match, navigate, useLocation } = await import("../../lib/router")
const { StatusProvider } = await import("../../shell/status")
const { t } = await import("../../i18n")
const { placeOf, SETTINGS_PAGE_IDS, settingsPath } = await import("./map")
const { default: Settings } = await import("./index")

const settingsRoutes = ROUTES.filter((r) => r.section === "settings")

function Here() {
  const location = useLocation()
  const found = settingsRoutes.map((r) => match(r.path, location)).find((m) => m !== null)
  return <StatusProvider>{found ? <Settings match={found} /> : null}</StatusProvider>
}

const realFetch = globalThis.fetch
const realMedia = window.matchMedia
let app: Mounted | undefined
let serverApps = "false"
let asked: string[] = []

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } })

const setting = (key: string, value: string) => ({ key, value, kind: "string", group: "x", isSet: true })

let several = false

beforeEach(() => {
  several = false
  serverApps = "false"
  asked = []
  globalThis.fetch = ((input: RequestInfo | URL) => {
    const url = new URL(input instanceof Request ? input.url : String(input), "http://localhost")
    asked.push(url.pathname)
    return Promise.resolve(
      url.pathname === "/api/v1/settings"
        ? json([
            setting("server.origin", "https://lab.example.net"),
            setting("panel.language", "en"),
            setting("machines.enabled", String(several)),
            setting("serverapps.enabled", serverApps),
          ])
        : json({ detail: "not here" }, 404),
    )
  }) as typeof fetch
})

afterEach(() => {
  app?.unmount()
  app = undefined
  globalThis.fetch = realFetch
  window.matchMedia = realMedia
})

async function open(path: string, narrow = false) {
  window.matchMedia = ((query: string) => ({
    matches: narrow && query.includes("47.99rem"),
    media: query,
    addEventListener: () => {},
    removeEventListener: () => {},
  })) as unknown as typeof window.matchMedia
  history.replaceState(null, "", path)
  app = mount(<Here />)
  await until(() => document.querySelector("[data-slot=settings-map]"), "the settings")
}

const map = () => document.querySelector<HTMLElement>("[data-slot=settings-map]")!
const pageTitle = () => map().querySelector("[data-slot=settings-map-page] h2")?.textContent
const button = (name: string) =>
  [...map().querySelectorAll<HTMLElement>("button")].find((b) => b.textContent?.includes(name))
const label = (id: (typeof SETTINGS_PAGE_IDS)[number]) => t(placeOf(id).label)

async function type(text: string) {
  const field = map().querySelector<HTMLInputElement>("input[type=search]")!
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(field, text)
  field.dispatchEvent(new Event("input", { bubbles: true }))
  await settle()
}

test("every address of the settings draws its page beside the map", async () => {
  several = true
  await open("/settings")
  expect(pageTitle()).toBe(label("general"))
  for (const id of SETTINGS_PAGE_IDS.filter((p) => placeOf(p).needs !== "apps")) {
    navigate(settingsPath(id))
    await until(() => pageTitle() === label(id), id)
  }
}, 30_000)

test("the pages for invited people come with server apps and are not there without them", async () => {
  await open("/settings/people")
  await until(() => button(label("general")), "the map")
  await settle()
  expect(button(label("people"))).toBeUndefined()
  expect(asked.filter((path) => path.startsWith("/api/v1/people"))).toEqual([])
  app?.unmount()
  serverApps = "true"
  await open("/settings/people")
  await until(() => pageTitle() === label("people"), "People")
  navigate(settingsPath("people/invite"))
  await until(() => pageTitle() === label("people/invite"), "the invitation")
})

test("a page inside a page takes the focus and has a way back", async () => {
  await open("/settings/system")
  const link = await until(() => map().querySelector<HTMLElement>('a[href="/settings/system/night"]'), "the row")
  await click(link)
  await until(() => document.activeElement?.textContent === label("system/night"), "the focus")
  await click(button(label("system"))!)
  await until(() => location.pathname === "/settings/system", "the page above")
})

test("the search opens the page of a row and gives the row the focus", async () => {
  await open("/settings")
  await type("cloudflare")
  await click(await until(() => button(t("settings.map.cloudflare.label")), "the result"))
  await until(() => location.pathname === "/settings/address/cloudflare", "the tunnel")
  await type("week")
  await click(await until(() => button(t("settings.general.weekStart.label")), "the result"))
  await until(() => location.pathname === "/settings/general", "General")
  const row = await until(() => document.activeElement?.closest("[data-slot=settings-row]"), "the row")
  expect(row.textContent).toContain(t("settings.general.weekStart.label"))
  await type("violin")
  await until(() => map().textContent?.includes(t("ui.settingsMap.nothing", { query: "violin" })), "nothing found")
})

test("a narrow screen shows the list first and then one page with a way back", async () => {
  await open("/settings", true)
  expect(map().dataset["shown"]).toBe("list")
  await until(() => map().textContent?.includes("lab.example.net"), "what is set")
  await click(button(label("address"))!)
  await until(() => map().dataset["shown"] === "page", "the page")
  expect(location.pathname).toBe("/settings/address")
  expect(document.querySelector("h1")?.textContent).toBe(label("address"))
  navigate("/settings/agents/rules")
  await until(() => document.querySelector("h1")?.textContent === label("agents/rules"), "the rules")
  const back = document.querySelector<HTMLElement>(`header [aria-label="${label("agents")}"]`)
  await click(back!)
  await until(() => location.pathname === "/settings/agents", "Agents")
  await click(document.querySelector<HTMLElement>(`header [aria-label="${t("shell.section.settings")}"]`)!)
  await until(() => map().dataset["shown"] === "list", "the list")
})

test("the pages of servers are not there until several are turned on", async () => {
  await open("/settings/servers")
  await until(() => map().querySelector("h2")?.textContent === label("general"), "General in its place")
  expect(button(label("servers"))).toBeUndefined()
})
