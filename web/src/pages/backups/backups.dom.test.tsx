import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import type { ReactNode } from "react"
import type { AppOverview, BackupItem, BackupStatus, Device } from "../../api/api.gen"
import { click, mount, press, settle, until, type Mounted } from "../../testing/dom"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { StatusProvider } = await import("../../shell/status")
const { FailureLine } = await import("../../shell/failures")
const { t } = await import("../../i18n")
const { default: Backups } = await import("./index")
const { CopiesPage } = await import("../phone/copies")
const { SpacePage } = await import("../phone/space")

const realFetch = globalThis.fetch
const realMedia = window.matchMedia
let app: Mounted | undefined
let st: BackupStatus
let server: BackupItem[]
let phone: BackupItem[]
let restart: { possible: boolean; started: number; busy?: string; stopped: [] }
let settings: Record<string, string>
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
  server = [item({})]
  phone = [item({ id: "ph_1", trigger: "weekly", phoneOnly: true })]
  restart = { possible: true, started: 5, stopped: [] }
  settings = { "backups.keep": "7", "backups.keepPhone": "7", "backups.beforeUpdates": "true" }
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
    if (path === "backups") return json({ items: url.searchParams.get("of") === "phone" ? phone : server })
    if (path === "system/restart") return json(restart)
    if (path === "storage")
      return json({ diskFree: 3, diskTotal: 100, threshold: 1, parts: [{ id: "backups", bytes: 9 }] })
    if (path === "settings")
      return json(
        Object.entries(settings).map(([k, value]) => ({ key: k, value, kind: "string", group: "x", isSet: true })),
      )
    if (path.startsWith("settings/")) return json({})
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
async function type(text: string) {
  const field = await until(() => document.querySelector<HTMLTextAreaElement>("[role=dialog] textarea"), "the field")
  Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!.call(field, text)
  field.dispatchEvent(new Event("input", { bubbles: true }))
  await settle()
}

for (const narrow of [false, true])
  test(`a restore asks for the key, waits for the restart and says what it did, ${narrow ? "narrow" : "wide"}`, async () => {
    server = [
      item({
        keyHere: false,
        contents: [{ kind: "app", owner: "skill:shop", path: "a", files: 0, bytes: 0, missing: "phone-off" }],
      }),
    ]
    open(<Backups />, narrow)
    await click(await button(t("backups.list.restoreOf", { when: "" }).trim()))
    await shows(t("backups.restore.missing", { count: 1 }))
    await shows(t("backups.restore.wait"))
    await type("PCBK1-WRONG")
    answers["POST backups/bk_1/restore"] = () => json({ detail: "no" }, 422)
    await click(await button(t("backups.restore.confirm"), await dialog()))
    await shows(t("backups.restore.keyWrong"))
    await type("PCBK1-RIGHT")
    answers["POST backups/bk_1/restore"] = () => {
      st = { ...st, pendingRestore: "bk_1" }
      return json({ id: "bk_1", step: "restore" })
    }
    await click(await button(t("backups.restore.confirm"), await dialog()))
    await shows(t("backups.hero.ready"))
    expect(asked.at(-1)?.body).toEqual({ recoveryKey: "PCBK1-RIGHT" })
    app?.unmount()
    st = { ...st, pendingRestore: undefined }
    restart = { ...restart, started: 6 }
    open(<Backups />, narrow)
    await shows(t("backups.hero.restoredWeek"))
    await click(await button(t("common.action.done")))
    await until(() => !document.body.textContent?.includes(t("backups.hero.restoredWeek")), "the end")
  })

test("a server that cannot restart itself gives the command", async () => {
  st = { ...st, pendingRestore: "bk_1" }
  restart = { ...restart, possible: false }
  open(<Backups />)
  await shows(t("backups.hero.readyByHand"))
  await shows("podman restart popcan")
  await click(await button(t("backups.restore.cancel")))
  await until(() => asked.some((x) => x.method === "DELETE" && x.path === "backups-restore"), "the cancel")
})

test("a new key is shown at once and saved by a word of the owner", async () => {
  answers["POST backups-key"] = () => {
    st = {
      ...st,
      keys: [
        { ...key, id: "k2", saved: false },
        { ...key, current: false },
      ],
    }
    return json({ keyId: "k2", recoveryKey: "PCBK1-ABCD" })
  }
  st = { ...st, keyBroken: true }
  open(<Backups />)
  await shows(t("backups.hero.stopped"))
  await click(await button(t("backups.key.new.confirm")))
  await click(await button(t("backups.key.new.confirm"), await dialog()))
  await shows("ABCD")
  await click(await button(t("backups.key.show.saved")))
  await until(() => asked.some((x) => x.path === "settings/backups.savedKey"), "the word")
  expect(asked.at(-1)?.body).toEqual({ value: "k2" })
})

test("the owner is asked before a backup goes, and one kept for good stays", async () => {
  server = [item({ pinned: true }), item({ id: "bk_2", created: nowS - 200_000 })]
  open(<Backups />)
  const menus = await until(() => {
    const list = [...document.querySelectorAll<HTMLElement>("[data-slot=more-menu]")]
    return list.length > 1 && list
  }, "the menus")
  menus.at(-1)!.focus()
  await press("Enter")
  await until(() => document.querySelector("[role=menu]"), "the menu")
  await click(await button(t("common.action.delete")))
  await shows(t("backups.delete.text"))
  await click(await button(t("common.action.delete"), await dialog()))
  await until(() => asked.some((x) => x.method === "DELETE" && x.path === "backups/bk_2"), "the end of it")
})

test("a full disk leads to the space, the failed backup says so", async () => {
  server = [item({ status: "failed", error: "no-space" }), item({ id: "bk_0", created: nowS - 90_000 })]
  open(<Backups />)
  await shows(t("backups.hero.failedRoom"))
  await shows(t("backups.broken.noSpace"))
  await click(await button(t("backups.hero.makeRoom")))
  expect(location.pathname).toBe("/phone/space")
})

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
  st = { ...st, needed: 50 }
  open(<SpacePage {...props} />, true)
  await shows(t("apps.phone.space.onlyFree", { size: "3 B" }))
  await button(t("apps.phone.space.freeUp"))
})

test("a backup whose key does not fit any more asks for the saved one", async () => {
  answers["POST backups/bk_1/restore"] = () => json({ detail: "no" }, 422)
  open(<Backups />)
  await click(await button(t("backups.list.restoreOf", { when: "" }).trim()))
  await click(await button(t("backups.restore.confirm"), await dialog()))
  await shows(t("backups.restore.keyHint"))
})

test("a restart that needs a new sign-in is followed all the same", async () => {
  st = { ...st, pendingRestore: "bk_1" }
  answers["POST system/restart"] = () => json({ detail: "sign in" }, 428)
  open(
    <>
      <Backups />
      <FailureLine />
    </>,
  )
  await click(await button(t("backups.hero.restart")))
  await click(await button(t("backups.restart.do"), await dialog()))
  await shows(t("auth.confirm.title"))
  answers["POST system/restart"] = () => json({})
  answers["POST session/password"] = () => json({})
  document.querySelector("[role=dialog] form")!.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }))
  await shows(t("backups.hero.restarting"))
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
  st = { ...st, needed: 1, phoneNeeded: 50 }
  open(<SpacePage {...props} />)
  await shows(t("apps.phone.space.lowCopyOnly", { total: "100 B", needed: "50 B" }))
})
