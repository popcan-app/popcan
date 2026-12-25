import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import { click, mount, settle, until, type Mounted } from "../testing/dom"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { t } = await import("../i18n")
const { navigate } = await import("../lib/router")
const { StatusProvider } = await import("../shell/status")
const { default: AppsPage } = await import("./apps")

const entries = Array.from({ length: 12 }, (_, n) => ({
  id: `com.example.a${n}`,
  package: `com.example.a${n}`,
  name: `App ${n}`,
  source: "fdroid",
  icon: {},
  installed: false,
  warnings: [],
}))
const phone = { state: "running", connected: true, off: false, usedBytes: 1, allBytes: 2 }
const answers: Record<string, unknown> = {
  "/apps": { apps: [], asks: 0, at: 0, auto: true, incoming: [], phone, updates: 0 },
  "/apps/updates/list": { auto: false, files: [], items: [], sources: 1 },
  "/apps/store": [
    { id: "fdroid", kind: "fdroid", name: "F-Droid", available: true, reviews: false, versions: true },
  ],
  "/apps/store/fdroid/search": { items: entries },
  "/apps/store/fdroid/app": { unavailable: "refused" },
}

let app: Mounted | undefined
let jobsDown = false
const asked: string[] = []
const realFetch = globalThis.fetch

beforeEach(() => {
  jobsDown = false
  asked.length = 0
  history.replaceState(null, "", "/apps?q=app")
  globalThis.fetch = ((input: RequestInfo | URL) => {
    const url = new URL(input instanceof Request ? input.url : String(input), "http://localhost")
    const path = url.pathname.replace("/api/v1", "")
    asked.push(path)
    const body = path === "/apps/jobs" ? (jobsDown ? undefined : { active: [], last: [] }) : answers[path]
    return Promise.resolve(
      new Response(JSON.stringify(body ?? { detail: "down" }), {
        status: body ? 200 : 503,
        headers: { "Content-Type": "application/json" },
      }),
    )
  }) as typeof fetch
  app = mount(
    <StatusProvider>
      <AppsPage />
    </StatusProvider>,
  )
})
afterEach(() => {
  app?.unmount()
  app = undefined
  globalThis.fetch = realFetch
})

const link = () => document.querySelector<HTMLElement>('a[href="/apps/store/fdroid/com.example.a11"]')
const shown = (text: string) =>
  [...document.querySelectorAll("p, span, div")].some((e) => e.textContent?.includes(text) && !e.closest("[hidden]"))

test("the store part of the list is there at once after a look at an app, with its place, focus and reasons", async () => {
  const row = (await until(link, "the last app")).closest("li")
  const pane = document.querySelector<HTMLElement>("[class*=phone-layout]")
  if (!row || !pane) throw new Error("no list")
  await click(await until(() => row.querySelector("button"), "Install"))
  await until(() => row.querySelector('[role="status"], [role="alert"], [class*=danger]'), "why not")
  const said = row.textContent ?? ""
  expect(said.length).toBeGreaterThan("App 11".length)
  pane.scrollTop = 700
  pane.dispatchEvent(new Event("scroll"))
  const searches = () => asked.filter((p) => p === "/apps/store/fdroid/search").length
  const before = searches()

  navigate("/apps/store/fdroid/com.example.a11")
  await until(() => link()?.closest("[hidden]"), "the page of the app")
  pane.scrollTop = 0
  navigate("/apps?q=app")
  await until(() => link() && !link()?.closest("[hidden]"), "the list")
  await settle()
  expect(pane.scrollTop).toBe(700)
  expect(document.activeElement?.getAttribute("href")).toBe("/apps/store/fdroid/com.example.a11")
  expect(link()?.closest("li")?.textContent).toBe(said)
  expect(searches()).toBe(before)

  navigate("/apps?q=other")
  await until(() => searches() > before, "another search")
  const again = await until(link, "the last app")
  expect(again.closest("li")?.textContent).not.toBe(said)
})

test("running installs that did not load are told", async () => {
  await until(link, "the list")
  expect(shown(t("apps.jobsFailed"))).toBe(false)
  app?.unmount()
  jobsDown = true
  app = mount(
    <StatusProvider>
      <AppsPage />
    </StatusProvider>,
  )
  await until(() => shown(t("apps.jobsFailed")), "the failure")
})
