import { afterEach, expect, test } from "bun:test"
import "../testing/dom"
import { tidy } from "./push"

const old = { fetch: globalThis.fetch, worker: Object.getOwnPropertyDescriptor(navigator, "serviceWorker") }

afterEach(() => {
  globalThis.fetch = old.fetch
  if (old.worker) Object.defineProperty(navigator, "serviceWorker", old.worker)
  else Reflect.deleteProperty(navigator, "serviceWorker")
})

test("notices of what was settled anywhere in the panel go, the others stay", async () => {
  const items: Record<string, object> = {
    inb_open: { status: "pending", unread: false },
    inb_new: { status: "open", unread: true },
    inb_answered: { status: "answered", unread: false },
    inb_read: { status: "open", unread: false },
    inb_stale: { status: "open", unread: true, stale: true },
  }
  globalThis.fetch = (async (input: RequestInfo | URL) => {
    const id = String(input).split("/").pop() ?? ""
    if (id === "inb_broken") return new Response("{}", { status: 500 })
    return new Response(JSON.stringify(items[id] ?? {}), {
      status: items[id] ? 200 : 404,
      headers: { "Content-Type": "application/json" },
    })
  }) as typeof fetch
  const left = new Set([...Object.keys(items), "inb_gone", "inb_broken"].map((id) => `/inbox/${id}`))
  left.add("/calls").add("/settings/notifications")
  Object.defineProperty(navigator, "serviceWorker", {
    configurable: true,
    value: {
      getRegistration: async () => ({
        scope: "http://localhost/push/",
        getNotifications: async () => [...left].map((path) => ({ data: { path }, close: () => left.delete(path) })),
      }),
    },
  })
  await tidy("/settings/notifications")
  expect([...left].toSorted()).toEqual(["/calls", "/inbox/inb_broken", "/inbox/inb_new", "/inbox/inb_open"])
})
