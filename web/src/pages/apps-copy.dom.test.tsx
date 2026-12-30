import { afterEach, expect, test } from "bun:test"
import type { AppRow } from "../api/api.gen"
import { mount, settle, until, type Mounted } from "../testing/dom"
import { AboutTab } from "./apps/about"
import { PermissionsTab } from "./apps/permissions"
import { StatusProvider } from "../shell/status"

const row: AppRow = {
  app: "com.example.shop@10",
  package: "com.example.shop",
  user: 10,
  label: "Shop",
  system: false,
  enabled: true,
  state: "ready",
  asks: [],
  unread: 0,
  versionCode: 1,
  versionName: "1",
}
const phone = { state: "running", connected: true, off: false, usedBytes: 1, allBytes: 2 } as const
const permissions = {
  package: "com.example.shop",
  permissions: [{ group: "camera", level: "deny", levels: ["use", "ask", "deny"], origin: "owner" }],
  notRequested: [],
}

let app: Mounted | undefined
const realFetch = globalThis.fetch

afterEach(() => {
  app?.unmount()
  app = undefined
  globalThis.fetch = realFetch
})

async function draw(features: string[]): Promise<string[]> {
  const asked: string[] = []
  globalThis.fetch = ((input: RequestInfo | URL) => {
    const url = new URL(input instanceof Request ? input.url : String(input), "http://localhost")
    const path = url.pathname.replace("/api/v1", "")
    asked.push(path + url.search)
    const body =
      path === "/device" ? { features } : path === "/device/apps/com.example.shop/permissions" ? permissions : undefined
    return Promise.resolve(
      new Response(JSON.stringify(body ?? { detail: "down" }), {
        status: body ? 200 : 503,
        headers: { "Content-Type": "application/json" },
      }),
    )
  }) as typeof fetch
  app = mount(
    <StatusProvider>
      <PermissionsTab row={row} phone={phone} main={undefined} copies={2} stamp={undefined} reload={() => undefined} />
    </StatusProvider>,
  )
  await until(() => asked.includes("/device"), "the phone")
  await settle()
  return asked
}

const text = () => document.body.textContent ?? ""

test("the page of a copy sets the permissions of that copy", async () => {
  const asked = await draw(["appPermissions", "appAccess", "appUsers", "notificationUsers"])
  await until(() => text().includes("Camera"), "the permissions")
  expect(asked).toContain("/device/apps/com.example.shop/permissions?user=10")
  expect(asked).toContain("/device/apps/com.example.shop/access?user=10")
  expect(asked.some((p) => p.startsWith("/device/apps/com.example.shop%4010/policy"))).toBe(true)
  expect(text()).not.toContain("This is a copy of the app")
})

test("a phone without settings per copy sends the owner to the main app", async () => {
  const asked = await draw(["appPermissions", "appAccess"])
  await until(() => text().includes("This is a copy of the app"), "the note")
  expect(asked.some((p) => /\/(permissions|access|policy)/.test(p))).toBe(false)
})

test("the page of a copy leads to the files of that copy", async () => {
  await draw([])
  app?.unmount()
  app = mount(
    <StatusProvider>
      <AboutTab row={row} phone={phone} main={undefined} copies={2} stamp={undefined} reload={() => undefined} />
    </StatusProvider>,
  )
  const link = await until(() => document.querySelector('a[href="/files?app=com.example.shop%4010"]'), "the files")
  expect(link.textContent).toContain("Files")
})
