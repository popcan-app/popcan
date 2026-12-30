import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import type { ReactNode } from "react"
import type { AppOverview, BackupItem, BackupStatus, Device } from "../../api/api.gen"
import { backupPlace, backupsServer } from "../../testing/backups"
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
const plan = { ...backupsServer().state.plan, schedule: "" }
let phone: BackupItem[]
let asked: { path: string; method: string; body: unknown }[]
let answers: Record<string, () => Response>

const nowS = Math.floor(Date.now() / 1000)
const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } })

const item = (over: Partial<BackupItem>): BackupItem => ({
  id: "bk_1",
  trigger: "manual",
  status: "done",
  created: nowS - 60,
  size: 1024,
  added: 10,
  places: [{ place: "here", state: "done" }],
  pinned: false,
  ...over,
})

beforeEach(() => {
  localStorage.clear()
  st = {
    devicesReady: true,
    phoneBytes: 2048,
    phoneCount: 1,
    phoneCopy: nowS - 60,
    running: false,
    free: 10 * 1024 ** 3,
  }
  needed = 1
  phone = [item({ id: "ph_1", trigger: "weekly" })]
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
    if (path === "backups") return json({ items: phone })
    if (path === "backups-phone-plan") return json(plan)
    if (path === "backups-places")
      return json({ items: [backupPlace(), backupPlace({ id: "nas", kind: "sftp" })], broken: false })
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

test("a copy says where it is still on its way to", async () => {
  const { nameIn } = await import("../backups/words")
  phone = [
    item({
      places: [
        { place: "here", state: "done" },
        { place: "nas", state: "waiting" },
      ],
    }),
  ]
  open(<CopiesPage {...props} />)
  await shows(t("backups.spot.onWay", { names: nameIn([backupPlace({ id: "nas", kind: "sftp" })], "nas") }))
})

test("a copy made before an update stands with its reason and can be kept", async () => {
  phone = [item({ id: "ph_1", trigger: "before-update", label: "app:com.example.notes" })]
  open(<CopiesPage {...props} />)
  await shows(t("apps.phone.copies.why.app", { app: "com.example.notes" }))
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
    expect(asked.at(-1)?.body).toBeUndefined()
    await until(() => !document.querySelector("[role=alertdialog]"), "the page")
    answers["POST backups/ph_1/restore"] = () => {
      st = {
        ...st,
        lastRestore: { id: "ph_1", finished: 9 },
      }
      return json({ id: "ph_1", step: "restore" })
    }
    await click(await button(t("apps.phone.copies.restoreOf", { when: "" }).trim()))
    await click(await button(t("apps.phone.copies.restore"), await dialog()))
    await shows(t("apps.phone.copies.done"))
    expect(asked.at(-1)?.body).toEqual({})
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

test("the plan of the phone always names this server and may name others", async () => {
  open(<CopiesPage {...props} />)
  await click(await button(t("apps.phone.copies.plan.title")))
  const dlg = await dialog()
  const boxes = await until(() => {
    const all = [...dlg.querySelectorAll<HTMLButtonElement>("[role=checkbox]")]
    return all.length === 2 ? all : undefined
  }, "the places")
  expect(boxes[0]?.disabled ?? boxes[0]?.getAttribute("aria-disabled")).toBeTruthy()
  await click(boxes[1]!)
  await click([...dlg.querySelectorAll<HTMLElement>("[role=radio]")][1]!)
  answers["PUT backups-phone-plan"] = () => json({ ...plan, preset: "full", places: ["here", "nas"] })
  await click(await button(t("common.action.save"), dlg))
  await until(() => asked.some((x) => x.path === "backups-phone-plan"), "the plan")
  expect(asked.at(-1)?.body).toEqual({ preset: "full", places: ["here", "nas"], schedule: "" })
})

test("the phone from before an update of its system can be brought back", async () => {
  st = { ...st, wayBack: { id: "upd", created: nowS - 60, until: nowS + 86_400 } }
  open(<CopiesPage {...props} />)
  await click(await button(t("apps.phone.copies.way.label")))
  await click(await button(t("apps.phone.copies.restore"), await dialog()))
  await until(() => asked.some((x) => x.path === "backups/upd/restore"), "the way back")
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

test("while the phone's server is away a copy that comes back goes on by itself", async () => {
  const away = { ...props, device: { ...device, away: { code: "line", machine: "m_1", since: 5 } } as Device }
  st = { ...st, lastRestore: { id: "ph_1", finished: 9, error: "failed" } }
  open(<CopiesPage {...away} />)
  await shows(t("machines.phone.away.copy"))
  expect(document.body.textContent).not.toContain(t("apps.phone.copies.restoreFailed"))
})

test("a phone on another server works on while its copy is saved", async () => {
  st = { ...st, phoneThere: true }
  phone = [item({ id: "ph_9", status: "running" })]
  open(<CopiesPage {...props} />)
  await shows(t("apps.phone.copies.copying"))
  await shows(t("backups.hero.runningText"))
  expect(document.body.textContent).not.toContain(t("apps.phone.copies.offText"))
})

test("a disk that is full elsewhere is not told with the numbers of this server", async () => {
  st = { ...st, phoneThere: true, free: 100, phoneNeeded: 5 }
  phone = [item({ id: "ph_9", status: "failed", error: "no-space" })]
  open(<CopiesPage {...props} />)
  await shows(t("apps.phone.copies.noRoomText"))
})

test("room for a backup but not for a copy of the phone says only that", async () => {
  st = { ...st, phoneNeeded: 50 }
  open(<SpacePage {...props} />)
  await shows(t("apps.phone.space.lowCopyOnly", { total: "100 B", needed: "50 B" }))
})

test("a phone that is not whole says that it stays off, also after the page was read", async () => {
  st = { ...st, lastRestore: { id: "ph_1", finished: 9, error: "failed", half: true } }
  localStorage.clear()
  open(<CopiesPage {...props} />)
  await shows(t("apps.phone.copies.restoreCutText"))
  expect(document.body.textContent).not.toContain(t("apps.phone.copies.restoreFailedText"))
})

test("a copy says what is missing in it, and one that is damaged is not brought back", async () => {
  phone = [item({ id: "ph_1", unread: 2, places: [{ place: "here", state: "damaged" }] })]
  open(<CopiesPage {...props} />)
  await shows(t("backups.own.unread", { count: 2 }))
  await shows(t("backups.spot.damaged"))
  const back = [...document.querySelectorAll<HTMLButtonElement>("button")].find((b) =>
    named(b).startsWith(t("apps.phone.copies.restoreOf", { when: "" }).trim()),
  )
  expect(back?.disabled).toBe(true)
})

test("copies that are damaged for good say that a new one is on its way", async () => {
  st.phoneAnew = true
  open(<CopiesPage {...props} />)
  await shows(t("apps.phone.copies.anew"))
})

test("a copy that waits says that the phone stays on, and the page says when the first one comes", async () => {
  st = { ...st, phoneCopy: undefined, phoneCount: 0, waiting: true, first: true }
  phone = [item({ id: "ph_2", status: "running", places: [] })]
  app = mount(
    <StatusProvider>
      <CopiesPage {...props} />
    </StatusProvider>,
  )
  await shows(t("apps.phone.copies.waitsText"))
  expect(document.body.textContent).not.toContain(t("apps.phone.copies.offText"))
  app.unmount()
  st = { ...st, waiting: false }
  phone = []
  app = mount(
    <StatusProvider>
      <CopiesPage {...props} />
    </StatusProvider>,
  )
  await shows(t("backups.phone.first"))
})

test("the owner may begin with an empty phone while the one of the other server is awaited", async () => {
  st = { ...st, arriving: true }
  open(<CopiesPage {...props} />)
  await shows(t("apps.phone.copies.arriving"))
  await click(await button(t("apps.phone.copies.beginEmpty")))
  await shows(t("apps.phone.copies.beginEmptyText"))
  expect(asked).toEqual([])
  answers["POST backups-arriving/empty"] = () => new Response(null, { status: 204 })
  answers["POST device/start"] = () => json(device)
  await click(await button(t("apps.phone.copies.beginEmpty"), await dialog()))
  await until(() => asked.some((x) => x.path === "device/start"), "the start")
  expect(asked.map((x) => x.path)).toEqual(["backups-arriving/empty", "device/start"])
})

test("a restore that could not reach the phone's server says so", async () => {
  st = { ...st, lastRestore: { id: "ph_1", finished: 9, error: "phone-away" } }
  localStorage.clear()
  open(<CopiesPage {...props} />)
  await shows(t("backups.trouble.phoneAway"))
  expect(document.body.textContent).not.toContain(t("apps.phone.copies.restoreFailedText"))
})

test("one app is put back alone out of a copy, and stands with its name", async () => {
  const work = { id: "pt_1", backup: "ph_1", kind: "app", what: "com.example.notes", state: "done", created: nowS }
  let works: object[] = []
  answers["GET backups-parts/of/ph_1"] = () =>
    json({ items: [{ kind: "app", what: "com.example.notes", name: "Notes", notes: ["no-keys"] }] })
  answers["GET backups-parts"] = () => json({ items: works })
  answers["POST backups-parts"] = () => {
    works = [{ ...work, keptUntil: nowS + 600_000 }]
    return json(work)
  }
  const apps = [{ package: "com.example.notes", label: "My notes" }] as unknown as AppOverview["apps"]
  open(<CopiesPage {...props} overview={{ ...overview, apps }} />)
  const more = await button(t("backups.list.moreOf", { when: "" }).trim())
  more.focus()
  await press("Enter")
  await click(await button(t("backups.part.title")))
  await click(await button("Notes", await dialog()))
  await shows(t("backups.part.noKeys"))
  await click(await button(t("backups.part.put"), await dialog()))
  await shows(t("backups.part.done", { name: "My notes" }))
  expect(asked).toEqual([
    { path: "backups-parts", method: "POST", body: { backup: "ph_1", kind: "app", what: "com.example.notes" } },
  ])
})
