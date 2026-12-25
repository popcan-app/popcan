import { afterEach, expect, mock, test } from "bun:test"
import type { ReactNode } from "react"
import { renderToStaticMarkup } from "react-dom/server"
import type { AppJob, AppJobs, AppRow, AppUpdates, AppUpdateView, Skill, StoreEntry } from "../api/api.gen"
import { match } from "../lib/router"
import { ROUTES } from "../routes"
import { StatusProvider } from "../shell/status"
import {
  busyRows,
  FILE_PATH,
  firstRows,
  FIRST_ROWS,
  idleSkills,
  isCurrent,
  listPath,
  rowStatus,
  sameRows,
  SHOWS,
  updateRows,
  viewOf,
} from "./apps-model"
import { Entries, installEntry } from "./apps/found"
import { InstalledRows, sameRow, type RowProps } from "./apps/installed"
import { rowsOf } from "./apps/list"
import { SkillBlock } from "./apps/skills"
import { entryFacts, entryStatus, type Known, type Mark } from "./store-model"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { default: AppsPage } = await import("./apps")

const NOW = 1_790_000_000
const noop = () => undefined
const realFetch = globalThis.fetch
afterEach(() => {
  globalThis.fetch = realFetch
})

const row = (n: number | string, over: Partial<AppRow> = {}): AppRow => ({
  app: `com.example.a${n}`,
  asks: [],
  enabled: true,
  label: `App ${n}`,
  package: `com.example.a${n}`,
  state: "ready",
  system: false,
  unread: 0,
  user: 0,
  versionCode: 3,
  versionName: "3.0",
  ...over,
})
const newer = { size: 1_000_000, source: "play", versionCode: 4, versionName: "4.0" }
const news = (pkg: string, over: Partial<AppUpdateView> = {}): AppUpdateView => ({
  installedCode: 3,
  label: "Notes",
  package: pkg,
  size: 1_000_000,
  source: "play",
  sourceName: "Google Play",
  versionCode: 4,
  versionName: "4.0",
  whatsNew: [{ kind: "text", text: "Faster" } as never],
  ...over,
})
const job = (over: Partial<AppJob> = {}): AppJob => ({
  app: "com.example.a1",
  auto: false,
  by: "owner",
  createdAt: 1,
  id: "job_1",
  kind: "install",
  status: "queued",
  updatedAt: NOW,
  ...over,
})
const jobs = (active: AppJob[], last: AppJob[] = []): AppJobs => ({ active, last })
const entry = (over: Partial<StoreEntry> = {}): StoreEntry => ({
  icon: {},
  id: "com.example.a1",
  installed: false,
  name: "Notes",
  package: "com.example.a1",
  source: "fdroid",
  warnings: [],
  ...over,
})
const known = (over: Partial<Known> = {}): Known => ({
  rows: [],
  jobs: undefined,
  marks: {},
  now: NOW * 1000,
  ...over,
})
const status = (over: Partial<Known> = {}, e: Partial<StoreEntry> = {}) => entryStatus(entry(e), known(over))

test("the button beside an app of a store follows the phone, the jobs and what was pressed", () => {
  expect(status()).toEqual({ kind: "available" })
  expect(status({ rows: [row(1)] })).toEqual({ kind: "installed" })
  expect(status({ rows: [row(1, { update: newer })] })).toEqual({ kind: "update" })
  expect(status({}, { installed: true })).toEqual({ kind: "installed" })
  expect(status({ rows: [row(1, { app: "com.example.a1@10", user: 10 })] })).toEqual({ kind: "available" })
  expect(status({ jobs: jobs([job({ status: "downloading", size: 10, received: 4 })]) })).toEqual({
    kind: "downloading",
    progress: 0.4,
  })
  expect(status({ jobs: jobs([job({ status: "waiting", reason: "phone-off" })]) }).kind).toBe("waiting")
  expect(status({ jobs: jobs([], [job({ status: "done", finishedAt: NOW - 2 })]) })).toEqual({ kind: "installing" })
  expect(status({ jobs: jobs([], [job({ status: "failed", reason: "storage", finishedAt: NOW - 2 })]) })).toEqual({
    kind: "failed",
    reason: "Not enough space on the phone",
    update: false,
  })
})

const marks = (mark: Mark) => ({ "com.example.a1": mark })

test("a pressed button waits for its job, and a failed update is tried again as an update", () => {
  expect(status({ marks: marks({ kind: "started" }) }).kind).toBe("waiting")
  const started = marks({ kind: "started", job: "job_1" })
  expect(status({ marks: started, jobs: jobs([]) }).kind).toBe("waiting")
  expect(status({ marks: started, jobs: jobs([], [job({ status: "cancelled" })]) }).kind).toBe("available")
  expect(status({ marks: marks({ kind: "blocked", reason: "No" }) })).toEqual({ kind: "blocked", reason: "No" })
  expect(status({ marks: marks({ kind: "blocked", reason: "No" }), rows: [row(1)] }).kind).toBe("installed")
  expect(status({ marks: marks({ kind: "failed", reason: "No" }), rows: [row(1, { update: newer })] })).toEqual({
    kind: "failed",
    reason: "No",
    update: true,
  })
})

test("Install in the list says why the phone can not have an app, and asks for no install then", async () => {
  const asked: string[] = []
  const answer = (app: object | undefined, unavailable?: string) => {
    globalThis.fetch = ((url: string | URL | Request, init?: RequestInit) => {
      asked.push(`${init?.method ?? "GET"} ${typeof url === "string" ? url : url instanceof URL ? url.href : url.url}`)
      const body = init?.method === "POST" ? job() : { app, unavailable }
      return Promise.resolve(Response.json(body))
    }) as typeof fetch
  }
  const app = {
    installable: true,
    source: "fdroid",
    id: "com.example.a1",
    package: "com.example.a1",
    versions: [{ code: 3, suggested: true }],
    states: [{ code: 3, state: "new" }],
  }
  answer({ ...app, installable: false, notInstallable: "country" })
  expect(await installEntry(entry())).toEqual({
    kind: "blocked",
    reason: "The store does not offer this app in your country",
  })
  answer({ ...app, states: [{ code: 3, state: "unfit" }] })
  expect((await installEntry(entry())).kind).toBe("blocked")
  answer(undefined, "phone-off")
  expect((await installEntry(entry())).kind).toBe("failed")
  expect(asked.some((a) => a.startsWith("POST"))).toBe(false)
  answer(app)
  expect(await installEntry(entry())).toEqual({ kind: "started", job: "job_1" })
  expect(asked.filter((a) => a.startsWith("POST"))).toHaveLength(1)
})

test("Install puts an app that only a profile has on the main phone, and an update goes to that profile", async () => {
  const sent: unknown[] = []
  const press = async (state: string) => {
    const app = {
      installable: true,
      installed: { versionCode: 3, signers: [], users: [10] },
      source: "fdroid",
      id: "com.example.a9",
      package: "com.example.a9",
      versions: [{ code: 3, suggested: true }],
      states: [{ code: 3, state }],
    }
    globalThis.fetch = ((_: unknown, init?: RequestInit) => {
      if (init?.method === "POST") sent.push(JSON.parse(init.body as string))
      return Promise.resolve(Response.json(init?.method === "POST" ? job() : { app }))
    }) as typeof fetch
    await installEntry(entry({ id: "com.example.a9", package: "com.example.a9" }))
  }
  await press("new")
  await press("update")
  expect(sent).toEqual([{ id: "com.example.a9" }, { id: "com.example.a9", users: [10] }])
})

test("a store row draws Install, the reason, Open and its facts", () => {
  const draw = (k: Partial<Known>, e: Partial<StoreEntry> = {}) =>
    renderToStaticMarkup(<Entries items={[entry(e)]} known={known(k)} start={noop} />)
  expect(draw({})).toContain('aria-label="Install Notes"')
  expect(draw({ marks: { "com.example.a1": { kind: "blocked", reason: "Too new" } } })).toContain("Too new")
  expect(draw({ rows: [row(1)] })).toContain('aria-label="Open Notes"')
  expect(draw({})).toContain('data-columns="2"')
  expect(entryFacts(entry({ rating: 4.51, price: { free: false, amount: "$2" }, license: "MIT" }))).toEqual([
    "Rated 4.5",
    "$2",
    "MIT",
  ])
})

test("news comes first on All, and the rest is behind Show all", () => {
  const rows = Array.from({ length: 300 }, (_, i) => row(i, i === 250 ? { update: newer } : {}))
  const all = rowsOf("all", rows, "yours", "")
  expect(all.shown).toHaveLength(FIRST_ROWS)
  expect(all.shown[0]?.app).toBe("com.example.a250")
  expect(all.all).toBe(300)
  expect(rowsOf("installed", rows, "yours", "").shown).toHaveLength(300)
  expect(rowsOf("installed", rows, "yours", "app 299").shown.map((r) => r.label)).toEqual(["App 299"])
  expect(firstRows([])).toEqual([])
  const own = [row(1), row(2, { system: true })]
  expect(rowsOf("installed", own, "system", "").shown.map((r) => r.label)).toEqual(["App 2"])
})

test("Updates has every newer version, of apps without an icon too, and leaves copies to their app", () => {
  const rows = [row(1, { update: newer }), row(2), row(1, { app: "com.example.a1@10", user: 10, update: newer })]
  const shown = updateRows(rows, [news("com.example.a1"), news("com.example.bare", { label: "Bare" })])
  expect(shown.map((r) => r.app)).toEqual(["com.example.a1", "com.example.bare"])
  expect(rowsOf("updates", rows, "yours", "bare", [news("com.example.bare")]).shown).toHaveLength(1)
})

test("what an app's row offers", () => {
  expect(rowStatus(row(1), undefined)).toBeUndefined()
  expect(rowStatus(row(1, { update: newer }), undefined)).toEqual({ kind: "available" })
  expect(rowStatus(row(1, { user: 10, update: newer }), undefined)).toBeUndefined()
  expect(rowStatus(row(1, { job: job({ status: "installing" }) }), undefined)).toEqual({ kind: "installing" })
  expect(rowStatus(row(1), news("com.example.a1", { failed: job({ status: "failed", reason: "download" }) }))).toEqual({
    kind: "failed",
    reason: "The download stopped",
  })
  const updates = { auto: false, checkedAt: NOW, files: [], items: [], sources: 1 } as AppUpdates
  expect(isCurrent(row(1), updates)).toBe(true)
  expect(isCurrent(row(1), undefined)).toBe(false)
  expect(isCurrent(row(1), { ...updates, checkedAt: undefined })).toBe(false)
  expect(isCurrent(row(1), { ...updates, files: [{ label: "", package: "com.example.a1", versionCode: 3 }] })).toBe(
    false,
  )
})

test("an answer that changed one app of 300 draws one row again", () => {
  const before = Array.from({ length: 300 }, (_, i) => row(i))
  const after = sameRows(
    before,
    before.map((r, i) => (i === 7 ? { ...r, unread: 2 } : { ...r })),
  )
  expect(after.flatMap((r, i) => (r === before[i] ? [] : [i]))).toEqual([7])
  const props: RowProps = {
    row: row(1),
    news: news("com.example.a1"),
    current: false,
    status: { kind: "available" },
    live: true,
    bare: false,
    now: 1,
    onUpdate: noop,
    onOpen: noop,
    onRemove: noop,
  }
  expect(sameRow(props, { ...props, news: news("com.example.a1"), status: { kind: "available" } })).toBe(true)
  expect(sameRow(props, { ...props, status: { kind: "installing" } })).toBe(false)
  expect(sameRow(props, { ...props, row: row(1) })).toBe(false)
})

const drawRow = (r: AppRow, updates?: AppUpdates, pressed: Record<string, Mark> = {}) =>
  renderToStaticMarkup(
    <InstalledRows
      rows={[r]}
      all={[r]}
      updates={updates}
      jobs={jobs([])}
      marks={pressed}
      start={noop}
      live
      main={undefined}
      reload={noop}
    />,
  )

test("a row links to its app, says what is new and does not claim what nobody checked", () => {
  expect(drawRow(row(1))).toContain('href="/apps/com.example.a1"')
  expect(drawRow(row(1))).not.toContain("Up to date")
  expect(drawRow(row(1, { state: "off", enabled: false }))).toContain("Turned off")
  const updates: AppUpdates = { auto: false, checkedAt: NOW, files: [], items: [news("com.example.a1")], sources: 1 }
  const html = drawRow(row(1, { update: newer, unread: 2 }), updates)
  for (const text of ["Faster", "Version 3.0 to 4.0", "Google Play", 'aria-label="Update App 1"', "More for App 1"])
    expect(html).toContain(text)
  expect(drawRow(row(2), updates)).toContain("Up to date")
  expect(
    drawRow(row(1, { update: newer }), updates, { "com.example.a1": { kind: "failed", reason: "It broke" } }),
  ).toContain("It broke")
  const failed = news("com.example.a1", { failed: job({ status: "failed", reason: "download" }) })
  const again = drawRow(row(1), { ...updates, items: [failed] }, { "com.example.a1": { kind: "started" } })
  expect(again).toContain("Starts soon")
  expect(again).not.toContain("The download stopped")
})

test("every view of the list has a page of its own", () => {
  for (const show of SHOWS) {
    const path = listPath(show, "fdroid", "a b")
    expect(ROUTES.find((r) => match(r.path, path))?.path).toBe(listPath(show))
    expect(viewOf(path)).toEqual({ kind: "list", show, source: "fdroid", q: "a b" })
  }
  expect(ROUTES.some((r) => r.path === FILE_PATH)).toBe(true)
})

test("apps in use come before the rows", () => {
  const rows = [row(1), row(2, { state: "agent", use: { kind: "agent", display: 2 } }), row(3, { state: "ask" })]
  expect(busyRows(rows).map((r) => r.label)).toEqual(["App 3", "App 2"])
})

const skill = (over: object) =>
  ({
    slug: "shop",
    app: "com.example.a1",
    state: "active",
    meta: { name: "Shop" },
    functions: [],
    ...over,
  }) as unknown as Skill

test("the page of an app lists its skills, and a list that did not load is no empty list", () => {
  const work = { busy: undefined, error: undefined, act: noop }
  const draw = (skills: Skill[] | undefined, failed = false, r = row(1)): string =>
    renderToStaticMarkup(
      <SkillBlock
        row={r}
        name="App 1"
        work={work}
        skills={skills}
        failed={failed}
        onRetry={noop}
        onTeach={noop}
        composer={<p>composer</p>}
      />,
    )
  const buy = { name: "buy", status: "approved", why: "Buy milk" }
  const ready = draw([skill({ functions: [buy] }), skill({ slug: "draft", meta: { name: "Draft one" } })])
  for (const text of ["Agent skills for App 1", "Buy milk", "Draft one", 'href="/skills/draft"', 'href="/skills"'])
    expect(ready).toContain(text)
  expect(idleSkills([skill({ functions: [buy] })], "com.example.a1")).toEqual([])
  const broken = draw(undefined, true)
  expect(broken).toContain("The skills did not load")
  expect(broken).toContain("composer")
  expect(broken).not.toContain("Teach it something")
  expect(draw([])).toContain("Teach it something")
  expect(draw([skill({ functions: [buy] })], false, row(1, { enabled: false }))).toContain("Turn the app on")
})

test("the page has one search, three views and Add", () => {
  const page: ReactNode = (
    <StatusProvider>
      <AppsPage />
    </StatusProvider>
  )
  const html = renderToStaticMarkup(page)
  expect(html.match(/type="search"/g)).toHaveLength(1)
  for (const text of ["All", "Installed", "Updates", "Add"]) expect(html).toContain(`>${text}<`)
  expect(html).not.toContain('data-slot="phone-layout-list"')
})
