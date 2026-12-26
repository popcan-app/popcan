import { afterEach, expect, mock, setSystemTime, test } from "bun:test"
import type { Aside } from "../lib/aside"
import { button, heading, mount, settle, until, type Mounted } from "../testing/dom"
import { Refusal, serve } from "../testing/server"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { App } = await import("../app")

let app: Mounted | undefined
let server: ReturnType<typeof serve> | undefined

afterEach(() => {
  setSystemTime()
  app?.unmount()
  server?.stop()
})

const NOW = Math.floor(Date.now() / 1000)
const aside = (over: Partial<Aside>): Aside => ({
  state: "frozen",
  step: "last",
  since: NOW,
  panel: "",
  code: "",
  ...over,
})

function open(said: () => unknown, session: () => unknown = () => new Refusal(503)) {
  server = serve({ "GET /session": session, "GET /main-server/aside": said })
  app = mount(<App />)
}

const text = () => document.body.textContent ?? ""

test("a server that stands aside says so instead of the panel", async () => {
  open(() => aside({}))
  await heading("Popcan is moving")
  expect(document.querySelector("a[href^=http]")).toBeNull()
})

test("a server that only does not answer is no move", async () => {
  open(() => new Refusal(503))
  await heading(/Popcan/)
  await until(() => server!.sent("GET", "/main-server/aside").length > 0, "the question")
  expect(text()).not.toContain("Popcan is moving")
})

test("a server without others stays the page of a server that is off", async () => {
  open(() => new Refusal(409, { code: "off" }))
  await until(() => server!.sent("GET", "/main-server/aside").length > 0, "the question")
  await button("Try now")
})

test("the old address leads to the new one and warns of passkeys", async () => {
  open(() => aside({ state: "helps", step: "", panel: "https://attic.example.com" }))
  await heading("Popcan moved")
  expect(document.querySelector('a[href="https://attic.example.com/"]')?.textContent).toBe("Open attic.example.com")
  expect(text()).toContain("Passkeys do not work at a new address")
  expect(text()).toContain("popcan take-back --the-other-is-off")
})

test("an address that still leads here is for the owner to change", async () => {
  open(() => aside({ state: "helps", step: "", panel: window.location.origin }))
  await heading("Point your address to the other server")
})

test("a server that was replaced warns of somebody else's one, and can be opened again", async () => {
  open(() => aside({ state: "replaced", step: "", panel: "https://attic.example.com" }))
  await heading("Another server is your Popcan now")
  expect(text()).toContain("do not sign in there")
  expect(text()).toContain("popcan take-back --the-other-is-off")
})

test("no link is made from an address that is not one of the web", async () => {
  open(() => aside({ state: "replaced", step: "", panel: "javascript:alert(1)" }))
  await heading("Another server is your Popcan now")
  expect(document.querySelector("a[href^=javascript]")).toBeNull()
})

test("when nobody took over the way back is shown only after a while", async () => {
  open(() => aside({ state: "given", step: "begin", since: NOW - 60 }))
  await heading("Popcan is moving")
  expect(text()).not.toContain("take-back")
  app?.unmount()
  server?.stop()
  open(() => aside({ state: "given", step: "begin", since: NOW - 3_600 }))
  await heading("The other server has not taken over")
  expect(text()).toContain("popcan take-back")
})

test("a new server that is silent before it was asked is no reason to act", async () => {
  open(() => aside({ state: "given", step: "begin", code: "silent", until: NOW + 150 }))
  await heading("The other server does not answer")
  expect(text()).toContain("back here in about 3 minutes")
  expect(text()).not.toContain("take-back")
})

test("a new server that is silent after it was asked is for the owner to look at", async () => {
  open(() => aside({ state: "given", step: "begin", code: "asked" }))
  await heading("The other server does not answer")
  expect(text()).toContain("does not take over by itself")
  expect(text()).toContain("popcan take-back")
})

test("the panel opens again once Popcan answers at the same address", async () => {
  let back = false
  open(
    () => aside(back ? { state: "main", step: "" } : {}),
    () => (back ? { hasOwner: true, hasPassword: true, passkeys: 0, signedIn: false } : new Refusal(503)),
  )
  await heading("Popcan is moving")
  await settle()
  back = true
  setSystemTime(Date.now() + 5_000)
  document.dispatchEvent(new Event("visibilitychange"))
  await heading("Welcome back")
})
