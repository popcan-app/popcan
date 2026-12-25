import { afterEach, expect, mock, test } from "bun:test"
import { goTo, heading, mount, until, type Mounted } from "./testing/dom"
import { Refusal, serve } from "./testing/server"

void mock.module("./lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { App } = await import("./app")
const kept = await import("./lib/kept-text")
const erased = await import("./lib/erased")

let app: Mounted | undefined
let server: ReturnType<typeof serve> | undefined

afterEach(() => {
  app?.unmount()
  server?.stop()
  kept.testing.clear()
  erased.testing.clear()
  goTo("/")
})

const session = { hasOwner: true, hasPassword: true, passkeys: 0 }

test("a page that is loaded again after the sign-in ended says that the text is kept", async () => {
  kept.noteText("home", "book a table")
  kept.testing.reload()
  server = serve({ "GET /session": () => ({ ...session, signedIn: false }) })
  app = mount(<App />)
  await heading("Welcome back")
  expect(document.body.textContent).toContain("is kept in this tab")
  expect(document.body.textContent).not.toContain("book a table")
})

test("an owner who is signed in leaves the used recovery page", async () => {
  goTo("/recover")
  server = serve({ "GET /session": () => ({ ...session, signedIn: true }) })
  app = mount(<App />)
  await until(() => window.location.pathname === "/", "the panel")
  expect(server.sent("POST", "/session/setup/check")).toEqual([])
})

test("an empty Popcan stands in place of the panel, though the sign-in is gone", async () => {
  let empty = false
  server = serve({
    "GET /session": () => ({ ...session, hasOwner: !empty, signedIn: !empty }),
    "POST /system/reset": () => {
      empty = true
      return {}
    },
    "GET /agreements": () => new Refusal(401),
  })
  app = mount(<App />)
  await erased.erasePopcan()
  await heading("Popcan is empty")
  await until(() => document.title.includes("Popcan is empty"), "the tab's title")
})
