import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import type { ComponentProps } from "react"
import { click, mount, until, type Mounted } from "../../testing/dom"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { ROUTES } = await import("../../routes")
const { match, useLocation } = await import("../../lib/router")
const { StatusProvider } = await import("../../shell/status")
const { PhoneContext } = await import("../../shell/phone")
const { t } = await import("../../i18n")
const { default: Calls } = await import("./index")

const routes = ROUTES.filter((r) => r.section === "calls")
const phone = {
  dial: () => undefined,
  check: () => undefined,
  snapshot: { connected: false },
} as unknown as ComponentProps<typeof PhoneContext>["value"]

function Here() {
  const location = useLocation()
  const found = routes.map((r) => match(r.path, location)).find((m) => m !== null)
  return (
    <StatusProvider>
      <PhoneContext value={phone}>{found ? <Calls match={found} /> : null}</PhoneContext>
    </StatusProvider>
  )
}

const thread = {
  id: "th_1",
  line: "l1",
  peer: "+15550142",
  name: "Marta",
  lastAt: 1,
  lastDir: "in",
  lastText: "Hi",
  unread: 0,
  hasCode: false,
  lure: false,
  blocked: false,
}
const answers: Record<string, unknown> = {
  "/api/v1/numbers": { lines: [], accounts: [], blocked: [], paused: false, unread: 0, threads: 1, hookOrigin: "" },
  "/api/v1/calls/overview": { trunks: [], routes: [], missed: 0, unheard: 0, toText: false },
  "/api/v1/numbers/threads": { items: [thread] },
  "/api/v1/calls": { items: [] },
  "/api/v1/settings": [],
}

const realFetch = globalThis.fetch
let app: Mounted | undefined

beforeEach(() => {
  globalThis.fetch = ((input: RequestInfo | URL) => {
    const { pathname } = new URL(input instanceof Request ? input.url : String(input), "http://localhost")
    const body = answers[pathname]
    return Promise.resolve(
      new Response(JSON.stringify(body ?? { detail: "not here" }), {
        status: body ? 200 : 404,
        headers: { "Content-Type": "application/json" },
      }),
    )
  }) as typeof fetch
})

afterEach(() => {
  app?.unmount()
  app = undefined
  globalThis.fetch = realFetch
})

const named = (name: string, selector: string) =>
  [...document.querySelectorAll<HTMLElement>(selector)].find((e) => e.textContent?.trim() === name)

test("Recent and Numbers have addresses of their own, and calls stand beside messages", async () => {
  history.replaceState(null, "", "/calls")
  app = mount(<Here />)
  await click(await until(() => named(t("inbox.calls.tabs.calls"), "button"), "the calls"))
  await until(() => document.body.textContent?.includes(t("numbersp.calls.empty.title")), "the list of calls")
  await click(await until(() => named(t("inbox.calls.tabs.numbers"), "button"), "the numbers"))
  await until(() => location.pathname === "/calls/numbers", "the address of Numbers")
  await until(() => document.body.textContent?.includes(t("numbersp.lines.empty.title")), "the lines")
  await click(await until(() => named(t("inbox.calls.tabs.recent"), "button"), "recent"))
  await until(() => location.pathname === "/calls", "the address of Recent")
})

test("a conversation has an address", async () => {
  history.replaceState(null, "", "/calls")
  app = mount(<Here />)
  const row = await until(
    () => [...document.querySelectorAll<HTMLElement>("button")].find((b) => b.textContent?.includes("Marta")),
    "the conversation",
  )
  await click(row)
  await until(() => location.pathname === "/calls/talk/th_1", "its address")
  expect(document.querySelector("[data-slot=phone-layout]")?.getAttribute("data-view")).toBe("detail")
})
