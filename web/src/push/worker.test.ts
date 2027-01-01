import { expect, test } from "bun:test"
import { install, OPEN_MESSAGE, ownPage, readNote, type PushWorkerScope } from "./worker"

type Client = Awaited<ReturnType<PushWorkerScope["clients"]["matchAll"]>>[number]

function worker(windows: Client[] = []) {
  const heard = new Map<string, (e: never) => void>()
  const shown: { title: string; options: NotificationOptions }[] = []
  const opened: string[] = []
  const sent: { input: string; init: RequestInit }[] = []
  install({
    location: { origin: "https://panel.example.com" },
    registration: {
      showNotification: async (title, options) => void shown.push({ title, options }),
      pushManager: { subscribe: async () => sub("https://push.example.com/again") },
    },
    clients: { matchAll: async () => windows, openWindow: async (url) => void opened.push(url) },
    fetch: async (input, init) => void sent.push({ input, init }),
    skipWaiting: async () => {},
    addEventListener: (type, listener) => void heard.set(type, listener),
  })
  const fire = async (type: string, event: object) => {
    let work: Promise<unknown> | undefined
    heard.get(type)?.({ ...event, waitUntil: (w: Promise<unknown>) => (work = w) } as never)
    await work
  }
  return { fire, shown, opened, sent }
}

const sub = (endpoint: string) =>
  ({
    endpoint,
    options: { applicationServerKey: new ArrayBuffer(65) },
    toJSON: () => ({ endpoint, keys: { p256dh: "BKey", auth: "secret" } }),
  }) as unknown as PushSubscription

const note = { tag: "t1", title: "Popcan", text: "A question waits for your answer.", path: "/inbox/inb_1" }
const press = (path: string) => ({ notification: { close: () => {}, data: { path } } })

function panel(answers: boolean, over: Partial<Client> = {}) {
  const got: unknown[] = []
  const seen = { got, focused: 0 }
  const client: Client = {
    url: "https://panel.example.com/chats",
    focused: false,
    visibilityState: "hidden",
    focus: async () => {
      seen.focused++
    },
    postMessage: (message, [port]) => {
      got.push(message)
      if (answers) (port as MessagePort).postMessage(true, [])
    },
    ...over,
  }
  return { client, seen }
}

test("a push is shown and one of a settled matter takes its place without a sound", async () => {
  const w = worker()
  await w.fire("push", { data: { json: () => note } })
  await w.fire("push", { data: { json: () => ({ ...note, text: "Settled.", quiet: true }) } })
  expect(w.shown.map((s) => [s.options.tag, s.options.silent, s.options.body])).toEqual([
    ["t1", false, note.text],
    ["t1", true, "Settled."],
  ])
})

test("a push nobody can read still shows something", async () => {
  const w = worker()
  await w.fire("push", { data: null })
  await w.fire("push", {
    data: {
      json: () => {
        throw new SyntaxError("not JSON")
      },
    },
  })
  await w.fire("push", { data: { json: () => ({ title: 4 }) } })
  expect(w.shown.map((s) => s.title)).toEqual(["Popcan", "Popcan", "Popcan"])
})

test("a notice opens pages of the panel only", () => {
  expect(["/inbox/inb_1", "/calls", "/settings/notifications"].map(ownPage)).toEqual([
    "/inbox/inb_1",
    "/calls",
    "/settings/notifications",
  ])
  for (const bad of ["//evil.example.com", "/\\evil.example.com", "https://evil.example.com", "javascript:0", "", 4])
    expect(ownPage(bad)).toBe("/inbox")
  expect(readNote(() => ({ ...note, path: "//evil.example.com" })).path).toBe("/inbox")
})

test("a notice has the picture of its app, from this server only", () => {
  expect(readNote(() => ({ ...note, icon: "/api/v1/icons/notes" })).icon).toBe("/api/v1/icons/notes")
  for (const icon of [undefined, "", "//evil.example.com/a.png", "https://evil.example.com/a.png"])
    expect(readNote(() => ({ ...note, icon })).icon).toBe("/icon-192.png")
})

test("a press goes to an open panel, the one in front first", async () => {
  const back = panel(true)
  const front = panel(true, { visibilityState: "visible" })
  const w = worker([back.client, front.client])
  await w.fire("notificationclick", press("/inbox/inb_1"))
  expect(front.seen).toEqual({ got: [{ kind: OPEN_MESSAGE, path: "/inbox/inb_1" }], focused: 1 })
  expect(back.seen.got).toEqual([])
  expect(w.opened).toEqual([])
})

test("a press opens a window when no panel answers", async () => {
  const deaf = panel(false)
  const w = worker([deaf.client])
  await w.fire("notificationclick", press("/calls"))
  expect(w.opened).toEqual(["/calls"])
  expect(deaf.seen.focused).toBe(0)
})

test("a new address is told with the one before", async () => {
  const w = worker()
  await w.fire("pushsubscriptionchange", { oldSubscription: sub("https://push.example.com/one") })
  const [call] = w.sent
  if (!call) throw new Error("nothing was sent")
  expect(call.input).toBe("/api/v1/push/here")
  expect(call.init.method).toBe("PUT")
  expect(call.init.headers).toMatchObject({ "X-Popcan": "1" })
  expect(JSON.parse(call.init.body as string)).toEqual({
    endpoint: "https://push.example.com/again",
    key: "BKey",
    secret: "secret",
    was: "https://push.example.com/one",
  })
})
