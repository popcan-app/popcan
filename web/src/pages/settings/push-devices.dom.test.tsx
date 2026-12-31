import { afterEach, expect, test } from "bun:test"
import { control, openPage, Refusal, says, there } from "../../testing/settings-page"
import { click, until } from "../../testing/dom"

const { Notifications } = await import("./notifications")

const KEY = "BAEC"
const DEVICE = {
  id: "psh_1",
  userAgent: "Mozilla/5.0 (Windows NT 10.0) Chrome/140.0",
  words: false,
  createdAt: 1796000000,
}
const OTHER = { ...DEVICE, id: "psh_2", userAgent: "Mozilla/5.0 (Linux; Android 16) Chrome/140.0 Mobile" }

let undo: (() => void)[] = []

afterEach(() => {
  for (const u of undo.toReversed()) u()
  undo = []
})

function put(on: object, name: string, value: unknown) {
  const old = Object.getOwnPropertyDescriptor(on, name)
  Object.defineProperty(on, name, { configurable: true, value })
  undo.push(() => {
    if (old) Object.defineProperty(on, name, old)
    else Reflect.deleteProperty(on, name)
  })
}

function browser({ allows = true, subscribed = false, key = [4, 1, 2] } = {}) {
  const did: string[] = []
  let right = subscribed ? "granted" : "default"
  let sub: object | null = null
  const make = (bytes: number[]) => ({
    endpoint: "https://push.example.com/one",
    options: { applicationServerKey: Uint8Array.from(bytes).buffer },
    toJSON: () => ({ endpoint: "https://push.example.com/one", keys: { p256dh: "BKey", auth: "secret" } }),
    unsubscribe: async () => {
      did.push("unsubscribe")
      sub = null
      return true
    },
  })
  if (subscribed) sub = make(key)
  const registration = {
    scope: "http://localhost/push/",
    active: {},
    pushManager: {
      getSubscription: async () => sub,
      subscribe: async (o: { applicationServerKey: Uint8Array }) => {
        did.push("subscribe")
        sub = make([...o.applicationServerKey])
        return sub
      },
    },
  }
  put(window, "isSecureContext", true)
  put(window, "PushManager", {})
  put(window, "Notification", {
    get permission() {
      return right
    },
    requestPermission: async () => {
      did.push("ask")
      right = allows ? "granted" : "denied"
      return right
    },
  })
  put(navigator, "serviceWorker", {
    register: async (file: string, { scope }: { scope: string }) => {
      did.push(`register ${file} ${scope}`)
      return registration
    },
    getRegistration: async () => registration,
  })
  return { did, subscribed: () => sub !== null }
}

const open = (answers: Record<string, unknown>) =>
  openPage(
    Notifications,
    { "GET /api/v1/inbox-mutes": [], ...answers },
    { settings: { "notify.apps": "push", "notify.failed": "push" } },
  )

test("nothing is asked of the browser before the owner presses, and a press turns notices on", async () => {
  const b = browser()
  const list: unknown[] = []
  const page = open({
    "GET /api/v1/push/devices": () => list,
    "POST /api/v1/push/key": { key: KEY },
    "POST /api/v1/push/devices": () => {
      list.push(DEVICE)
      return DEVICE
    },
    "PUT /api/v1/push/here": DEVICE,
  })
  const start = await there("Turn on")
  expect(b.did).toEqual([])
  expect(page.asked).toEqual([])
  await click(start)
  await says("Chrome on Windows")
  await says("This device")
  expect(b.did).toEqual(["ask", "register /push-worker.js /push/", "subscribe"])
  expect(page.asked.find((a) => a.path === "/api/v1/push/devices")?.body).toEqual({
    endpoint: "https://push.example.com/one",
    key: "BKey",
    secret: "secret",
    words: false,
  })
  expect(control("Turn on")).toBeUndefined()
  page.close()
})

test("a browser that says no is told how to allow it", async () => {
  const b = browser({ allows: false })
  const page = open({ "GET /api/v1/push/devices": [] })
  await click(await there("Turn on"))
  await says("This browser blocks notifications from Popcan")
  expect(b.did).toEqual(["ask"])
  expect(page.asked).toEqual([])
  page.close()
})

test("without https there is a sentence and no button, and other devices stay", async () => {
  browser()
  put(window, "isSecureContext", false)
  const page = open({ "GET /api/v1/push/devices": [OTHER] })
  await says("This needs an https address")
  await says("Chrome on Android")
  expect(control("Turn on")).toBeUndefined()
  page.close()
})

test("a subscription with an old key is made anew", async () => {
  const b = browser({ subscribed: true, key: [9, 9, 9] })
  let on = false
  const page = open({
    "GET /api/v1/push/devices": () => (on ? [DEVICE] : []),
    "PUT /api/v1/push/here": () => (on ? DEVICE : new Refusal(500)),
    "POST /api/v1/push/key": { key: KEY },
    "POST /api/v1/push/devices": () => {
      on = true
      return DEVICE
    },
  })
  await click(await there("Turn on"))
  await says("Chrome on Windows")
  expect(b.did.slice(-2)).toEqual(["unsubscribe", "subscribe"])
  page.close()
})

test("a device that was ended elsewhere ends in its browser too", async () => {
  const b = browser({ subscribed: true })
  const page = open({ "GET /api/v1/push/devices": [], "PUT /api/v1/push/here": new Refusal(404) })
  await there("Turn on")
  expect(b.subscribed()).toBe(false)
  page.close()
})

test("a device is tested, shows words and is removed", async () => {
  const b = browser({ subscribed: true })
  let list = [DEVICE, OTHER]
  const page = open({
    "GET /api/v1/push/devices": () => list,
    "PUT /api/v1/push/here": DEVICE,
    "POST /api/v1/push/devices/psh_2/test": new Refusal(502, { code: "unreached", detail: "x" }),
    "DELETE /api/v1/push/devices/psh_1": () => {
      list = [OTHER]
      return {}
    },
  })
  await click(await there("Send a test to Chrome on Windows"))
  await says("Sent. It should appear")
  await click(await there("Show what notifications say on Chrome on Android"))
  await until(() => page.asked.find((a) => a.method === "PATCH"), "the choice")
  expect(page.asked.find((a) => a.method === "PATCH")).toEqual({
    method: "PATCH",
    path: "/api/v1/push/devices/psh_2",
    body: { words: true },
  })
  await click(await there("Stop notifications on Chrome on Windows"))
  await until(() => !b.subscribed(), "the end here")
  await until(() => !control("Stop notifications on Chrome on Windows"), "the row gone")
  expect(control("Stop notifications on Chrome on Android")).toBeDefined()
  page.close()
})
