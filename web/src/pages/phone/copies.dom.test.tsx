import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import type { ReactNode } from "react"
import type { AppOverview, BackupItem, BackupStatus, Device } from "../../api/api.gen"
import { click, mount, press, until, type Mounted } from "../../testing/dom"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { StatusProvider } = await import("../../shell/status")
const { t } = await import("../../i18n")
const { CopiesPage } = await import("./copies")
const { SpacePage } = await import("./space")

const realFetch = globalThis.fetch
const realMedia = window.matchMedia
let app: Mounted | undefined
let st: BackupStatus
let needed: number
let phone: BackupItem[]
let asked: { path: string; method: string; body: unknown }[]
let answers: Record<string, () => Response>

const nowS = Math.floor(Date.now() / 1000)
const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } })

const item = (over: Partial<BackupItem>): BackupItem => ({
  id: "bk_1",
  trigger: "schedule",
  status: "done",
  created: nowS - 60,
  size: 1024,
  parts: [],
  contents: [],
  devices: [],
  pinned: false,
  keyHere: true,
  keyId: "k1",
  ...over,
})
const key = { id: "k1", created: nowS - 9000, current: true, onServer: true, saved: true }

beforeEach(() => {
  localStorage.clear()
  st = {
    bytes: 1,
    count: 1,
    devicesReady: true,
    keep: 7,
    keyBroken: false,
    keys: [key],
    phoneBytes: 2048,
    phoneCount: 1,
    phoneKeep: 7,
    phoneCopy: nowS - 60,
    running: false,
    schedule: "0 18 * * *",
    scheduleValid: true,
    free: 10 * 1024 ** 3,
  }
  needed = 1
  phone = [item({ id: "ph_1", trigger: "weekly", phoneOnly: true })]
  asked = []
  answers = {}
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(input instanceof Request ? input.url : String(input), "http://localhost")
    const path = url.pathname.replace("/api/v1/", "")
    const method = init?.method ?? "GET"
    const body: unknown = typeof init?.body === "string" ? JSON.parse(init.body) : undefined
    if (method !== "GET") asked.push({ path, method, body })
    const own = answers[`${method} ${path}`]
    if (own) return own()
    if (path === "backups-status") return json(st)
    if (path === "backups") return json({ items: url.searchParams.get("of") === "phone" ? phone : [] })
    if (path === "backups-own/status") return json({ needed })
    if (path === "storage")
      return json({ diskFree: 3, diskTotal: 100, threshold: 1, parts: [{ id: "backups", bytes: 9 }] })
    return json({ detail: "not here" }, 404)
  }) as typeof fetch
})

afterEach(() => {
  app?.unmount()
  app = undefined
  globalThis.fetch = realFetch
  window.matchMedia = realMedia
})

function open(node: ReactNode, narrow = false) {
  window.matchMedia = ((query: string) => ({
    matches: narrow && query.includes("47.99rem"),
    media: query,
    addEventListener: () => {},
    removeEventListener: () => {},
  })) as unknown as typeof window.matchMedia
  app = mount(<StatusProvider>{node}</StatusProvider>)
}

const shows = (text: string) => until(() => document.body.textContent?.includes(text), text)
const named = (b: HTMLElement) => b.getAttribute("aria-label") ?? b.textContent?.trim() ?? ""
const button = (name: string, root: ParentNode = document) =>
  until(
    () =>
      [...root.querySelectorAll<HTMLElement>("button:not(:disabled), a, [role=menuitem]")].find((b) =>
        named(b).startsWith(name),
      ),
    `the button ${name}`,
  )
const dialog = () => until(() => document.querySelector("[role=dialog], [role=alertdialog]"), "the dialog")

const device = { state: "running", connected: true, features: [] } as unknown as Device
const overview = { apps: [], phone: { state: "stopped" } } as unknown as AppOverview
const props = {
  device,
  overview,
  live: false,
  prefs: undefined,
  prefsError: undefined,
  setPrefs: () => undefined,
  reload: () => undefined,
}

test("the copy made before an update of the system stands with its reason and can be kept", async () => {
  phone = [item({ id: "ph_1", trigger: "before-update", label: "image", phoneOnly: true })]
  open(<CopiesPage {...props} />)
  await shows(t("apps.phone.copies.why.image"))
  const menu = await until(() => [...document.querySelectorAll<HTMLElement>("[data-slot=more-menu]")].at(-1), "a menu")
  menu.focus()
  await press("Enter")
  await click(await button(t("backups.list.keep")))
  await until(() => asked.some((x) => x.path === "backups/ph_1/pin"), "kept")
  expect(asked.at(-1)?.body).toEqual({ pinned: true })
})

for (const narrow of [false, true])
  test(`a copy of the phone is made, brought back and deleted as a backup, ${narrow ? "narrow" : "wide"}`, async () => {
    open(<CopiesPage {...props} />, narrow)
    await click(await button(t("apps.phone.copies.save")))
    await shows(t("apps.phone.copies.saveText"))
    answers["POST backups"] = () => json(item({ id: "ph_2", status: "running" }))
    await click(await button(t("apps.phone.copies.saveDo"), await dialog()))
    await until(() => asked.some((x) => x.method === "POST" && x.path === "backups"), "the copy")
    expect(asked.at(-1)?.body).toEqual({ phone: true })
    await until(() => !document.querySelector("[role=alertdialog]"), "the page")
    answers["POST backups/ph_1/restore"] = () => {
      st = {
        ...st,
        lastRestore: { id: "ph_1", devicesSkipped: false, needsRestart: false, phoneOnly: true, finished: 9 },
      }
      return json({ id: "ph_1", step: "restore", phoneOnly: true })
    }
    await click(await button(t("apps.phone.copies.restoreOf", { when: "" }).trim()))
    await click(await button(t("apps.phone.copies.restore"), await dialog()))
    await shows(t("apps.phone.copies.done"))
    expect(asked.at(-1)?.body).toEqual({ phoneOnly: true })
    await until(() => !document.querySelector("[role=alertdialog]"), "the page")
    ;(
      await until(() => document.querySelector<HTMLElement>("[data-slot=more-menu]:not(:disabled)"), "the menu")
    ).focus()
    await press("Enter")
    await until(() => document.querySelector("[role=menu]"), "the menu")
    await click(await button(t("common.action.delete")))
    await click(await button(t("common.action.delete"), await dialog()))
    await until(() => asked.some((x) => x.method === "DELETE" && x.path === "backups/ph_1"), "the end of it")
    expect(asked.some((x) => x.path.includes("snapshots"))).toBe(false)
  })

test("the space page warns when the next backup has no room", async () => {
  needed = 50
  open(<SpacePage {...props} />, true)
  await shows(t("apps.phone.space.onlyFree", { size: "3 B" }))
  await button(t("apps.phone.space.freeUp"))
})

test("a copy that was not brought back is told also to who comes later, until it is read", async () => {
  st = {
    ...st,
    lastRestore: {
      id: "ph_1",
      devicesSkipped: false,
      needsRestart: false,
      phoneOnly: true,
      finished: 9,
      error: "failed",
    },
  }
  open(<CopiesPage {...props} />)
  await shows(t("apps.phone.copies.restoreFailed"))
  await click(await button(t("common.action.done")))
  app?.unmount()
  open(<CopiesPage {...props} />)
  await shows(t("apps.phone.copies.about"))
})

test("room for a backup but not for a copy of the phone says only that", async () => {
  st = { ...st, phoneNeeded: 50 }
  open(<SpacePage {...props} />)
  await shows(t("apps.phone.space.lowCopyOnly", { total: "100 B", needed: "50 B" }))
})
