import { expect, test } from "bun:test"
import type { AppJob, AppJobs, CatalogueInfo, CatalogueVersion, StoreApp, StoreVersionState } from "../api/api.gen"
import { GROUPS } from "../lib/app-settings"
import { listPath } from "./apps-model"
import {
  addRecent,
  androidName,
  canRetry,
  dataRows,
  firstSource,
  levelsOf,
  onMain,
  openPath,
  otherSigner,
  pictureUrl,
  ratingBars,
  readRecent,
  searchPath,
  sourceError,
  startLevel,
  storeContent,
  storeFacts,
  storeLinks,
  storePath,
  storeState,
  storeVersions,
  targetUser,
  unavailableText,
  updateUsers,
  wayOut,
} from "./store-model"

const NOW = 1_790_000_000

function version(code: number, over: Partial<CatalogueVersion> = {}): CatalogueVersion {
  return { abis: [], code, fits: true, name: `${code}.0`, permissions: [], signers: [], whatsNew: [], ...over }
}

function app(over: Partial<StoreApp> = {}): StoreApp {
  return {
    antiFeatures: [],
    by: {},
    categories: [],
    dataSafety: [],
    description: [],
    icon: {},
    id: "com.example.notes",
    installable: true,
    links: {},
    name: "Notes",
    package: "com.example.notes",
    screenshots: [],
    source: "fdroid",
    states: [{ code: 3, state: "new" }],
    versions: [version(3, { suggested: true })],
    warnings: [],
    whatsNew: [],
    ...over,
  }
}

function job(over: Partial<AppJob>): AppJob {
  return {
    app: "com.example.notes",
    auto: false,
    by: "owner",
    createdAt: NOW,
    id: "job_1",
    kind: "install",
    status: "queued",
    updatedAt: NOW,
    ...over,
  }
}

const jobs = (active: AppJob[], last: AppJob[] = []): AppJobs => ({ active, last })
const here = { signers: [], versionCode: 2 }
const withState = (state: StoreVersionState["state"], over: Partial<StoreApp> = {}) =>
  app({ states: [{ code: 3, state }], ...over })

const kind = (a: StoreApp, j?: AppJobs) => storeState(a, j, NOW * 1000)

test("the store button follows the app, its version and the work under way", () => {
  expect(kind(app())).toEqual({ kind: "not-installed" })
  expect(kind(withState("update", { installed: here }))).toEqual({ kind: "update", version: "3.0" })
  expect(kind(withState("installed", { installed: here }))).toEqual({ kind: "installed" })
  expect(kind(withState("other-signer", { installed: here }))).toEqual({ kind: "installed" })
  expect(kind(withState("unfit")).kind).toBe("unavailable")
  expect(kind(app({ installable: false, notInstallable: "paid" })).kind).toBe("unavailable")
  expect(kind(app({ versions: [], states: [] })).kind).toBe("unavailable")
  expect(kind(app(), jobs([job({})])).kind).toBe("waiting")
  expect(kind(app(), jobs([job({ status: "downloading", size: 10, received: 5 })]))).toEqual({
    kind: "installing",
    progress: 0.5,
  })
  expect(kind(withState("update", { installed: here }), jobs([job({ status: "installing" })])).kind).toBe("updating")
  expect(kind(app(), jobs([job({ app: "com.example.other" })])).kind).toBe("not-installed")
})

test("a failure shows for a day and only while it can be tried again", () => {
  const failed = (finishedAt: number) => jobs([], [job({ status: "failed", reason: "storage", finishedAt })])
  const at = NOW * 1000
  expect(storeState(app(), failed(NOW - 60), at)).toMatchObject({ kind: "failed", installed: false })
  expect(storeState(app(), failed(NOW - 2 * 86_400), at).kind).toBe("not-installed")
  expect(storeState(withState("installed", { installed: here }), failed(NOW - 60), at).kind).toBe("installed")
  const later = jobs([], [job({ status: "cancelled" }), job({ status: "failed", finishedAt: NOW })])
  expect(storeState(app(), later, at).kind).toBe("not-installed")
})

test("versions say why one cannot be installed", () => {
  const a = app({
    installed: here,
    versions: [version(5), version(4, { suggested: true }), version(3), version(2), version(1), version(9)],
    states: [
      { code: 5, state: "update" },
      { code: 4, state: "update" },
      { code: 3, state: "unfit" },
      { code: 2, state: "installed" },
      { code: 1, state: "older" },
      { code: 9, state: "other-signer" },
    ],
  })
  const list = storeVersions(a)
  expect(list.map((v) => v.state)).toEqual(["available", "newest", "available", "installed", "older", "available"])
  expect(list.map((v) => v.reason !== undefined)).toEqual([false, false, true, false, false, true])
  expect(otherSigner(withState("other-signer", { installed: here }))).toBe(true)
  expect(otherSigner(withState("other-signer"))).toBe(false)
})

test("store texts keep lists together", () => {
  expect(
    storeContent([
      { kind: "heading", text: "New" },
      { kind: "item", text: "a" },
      { kind: "item", text: "b" },
      { kind: "paragraph", text: "p" },
      { kind: "item", text: "c" },
    ]),
  ).toEqual([
    { type: "heading", text: "New" },
    { type: "list", items: ["a", "b"] },
    { type: "paragraph", text: "p" },
    { type: "list", items: ["c"] },
  ])
})

test("facts leave out what the store does not say", () => {
  const f = storeFacts(app(), "fdroid")
  expect(f.purchases).toBeUndefined()
  expect(f.rating).toBeUndefined()
  expect(f.size).toBeUndefined()
  expect(storeFacts(app(), "play").purchases).toBeUndefined()
  expect(storeFacts(app({ inAppPurchases: "" }), "play").purchases).toBe(false)
  expect(storeFacts(app({ inAppPurchases: "$1 to $9" }), "play").purchases).toBe(true)
  expect(androidName(26)).toBe("8")
  expect(androidName(1)).toBeUndefined()
  expect(ratingBars({ ratings: { average: 4, count: 9, stars: [1, 2, 3, 4, 5] } })).toEqual([5, 4, 3, 2, 1])
  expect(ratingBars({ ratings: { average: 4, count: 9, stars: [] } })).toBeUndefined()
  expect(ratingBars({ ratings: { average: 4, count: 9, stars: [0, 0, 0, 0, 0] } })).toBeUndefined()
})

test("declared data groups by kind and says when there is none", () => {
  expect(dataRows([]).map((r) => r.id)).toEqual(["shared", "collected"])
  const rows = dataRows([
    { kind: "collected", name: "Email", purpose: "Account" },
    { kind: "collected", name: "Place" },
    { kind: "security", name: "Encrypted" },
  ])
  expect(rows.map((r) => r.id)).toEqual(["shared", "collected", "security"])
  expect(rows[1]?.value).toBe("Email (Account), Place")
})

test("links carry where they lead and the maker's address", () => {
  const links = storeLinks({
    links: { source: "https://www.example.org/x", store: "https://store.example" },
    by: { website: "https://example.com", email: "hi@example.com" },
  })
  expect(links.map((l) => [l.kind, l.description])).toEqual([
    ["website", "example.com"],
    ["source", "example.org"],
    ["email", "hi@example.com"],
  ])
})

test("only real permission levels are offered before an app starts", () => {
  for (const g of GROUPS) expect(levelsOf(g, false)).toContain("deny")
  expect(levelsOf("camera", true)).toEqual(["use", "ask", "deny"])
  expect(levelsOf("location", false)).not.toContain("allow")
  expect(levelsOf("location", true)).toContain("allow")
  expect(startLevel("camera", false, { all: true, exclude: [] })).toBe("use")
  expect(startLevel("camera", false, { all: true, exclude: ["camera"] })).toBe("ask")
  expect(startLevel("contacts", false, { all: false, exclude: [] })).toBe("ask")
})

const source = (id: string, available: boolean, reason?: CatalogueInfo["reason"]): CatalogueInfo => ({
  id,
  kind: "fdroid",
  name: id,
  available,
  reason,
  reviews: false,
  versions: true,
})

test("sources: the first that answers is shown, every reason has words", () => {
  expect(firstSource([source("play", false, "unsupported"), source("fdroid", true)])).toBe("fdroid")
  expect(firstSource([source("play", false, "unsupported"), source("fdroid", false, "loading")])).toBe("fdroid")
  expect(firstSource([source("play", false, "unsupported")])).toBe("play")
  expect(firstSource([])).toBe("")
  expect(firstSource([source("play", true), source("fdroid", true)])).toBe("play")
  expect(firstSource([source("play", false, "off"), source("fdroid", true)])).toBe("fdroid")
  const reasons = ["loading", "unreachable", "broken", "phone-off", "off", "unsupported", "signed-out", "refused"]
  const said = [...reasons, "rate-limited"].map((r) => unavailableText(r, "Shop"))
  expect(new Set(said.map((x) => x.title)).size).toBe(said.length)
  expect(said.every((x) => `${x.title}${x.text}`.includes("Shop") || x.text.includes("Popcan Store"))).toBe(true)
  expect(unavailableText("toString", "Shop")).toEqual(unavailableText("refused", "Shop"))
  expect(wayOut("off")?.href).toBe("/phone/services")
  expect(wayOut("signed-out")?.href).toBe("/phone/services")
  expect(wayOut("unsupported")?.href).toBe("/phone/android")
  expect(wayOut("toString")).toBeUndefined()
  expect(canRetry("rate-limited")).toBe(true)
  expect(canRetry("unsupported")).toBe(false)
  expect(canRetry("off")).toBe(false)
  expect(canRetry("unreachable")).toBe(true)
  expect(sourceError(undefined)).toBeUndefined()
  expect(sourceError("bad_index")).not.toBe(sourceError("who-knows"))
})

test("addresses and pictures are escaped", () => {
  expect(listPath("all", "", " ")).toBe("/apps")
  expect(listPath("installed", "fdroid", "a&b")).toBe("/apps/installed?source=fdroid&q=a%26b")
  expect(storePath("src_1", "a/b")).toBe("/apps/store/src_1/a%2Fb")
  expect(pictureUrl(undefined)).toBeUndefined()
  expect(pictureUrl("a/b", "large")).toBe("/api/v1/apps/pictures/a%2Fb?size=large")
})

test("looked at apps: newest first, once each, broken storage is empty", () => {
  let list = readRecent(null)
  for (let i = 0; i < 9; i++) list = addRecent(list, { source: "fdroid", id: `a${i}`, name: `A${i}` })
  expect(list).toHaveLength(6)
  list = addRecent(list, { source: "fdroid", id: "a5", name: "Again" })
  expect(list[0]?.name).toBe("Again")
  expect(list.filter((r) => r.id === "a5")).toHaveLength(1)
  expect(readRecent(JSON.stringify(list))).toEqual(list)
  expect(readRecent("{")).toEqual([])
  expect(readRecent('{"a":1}')).toEqual([])
  expect(readRecent('[1,null,{"source":"x"},{"source":"x","id":"y","name":"z","icon":4}]')).toEqual([])
})

test("a page read before its install ended does not offer the install again", () => {
  const done = (over: Partial<AppJob> = {}) =>
    jobs([], [job({ status: "done", versionCode: 3, finishedAt: NOW - 2, ...over })])
  expect(kind(app(), done())).toEqual({ kind: "installing", progress: null })
  expect(kind(withState("update", { installed: here }), done())).toEqual({ kind: "updating", progress: null })
  expect(kind(withState("installed", { installed: { signers: [], versionCode: 3 } }), done()).kind).toBe("installed")
  expect(kind(app(), done({ finishedAt: NOW - 60 })).kind).toBe("not-installed")
  expect(kind(withState("update", { installed: here }), done({ versionCode: 2 })).kind).toBe("update")
})

test("the way back from a store page does not follow the pasted link again", () => {
  const link = "https://f-droid.org/packages/com.example.notes"
  expect(searchPath("all", "fdroid", link)).toBe("/apps?source=fdroid")
  expect(searchPath("all", "", "market://details?id=com.example.notes")).toBe("/apps")
  expect(searchPath("updates", "fdroid", " notes")).toBe(listPath("updates", "fdroid", " notes"))
})

test("an app of a profile only can still go to the main phone, and its update stays in the profile", () => {
  const copy = { signers: [], versionCode: 3, users: [10] }
  expect(kind(withState("new", { installed: copy }))).toEqual({ kind: "not-installed" })
  expect(kind(withState("update", { installed: copy })).kind).toBe("update")
  expect(onMain(app({ installed: copy }))).toBe(false)
  expect(onMain(app({ installed: here }))).toBe(true)
  expect(updateUsers(app({ installed: copy }))).toEqual([10])
  expect(updateUsers(app({ installed: { ...copy, users: [0, 10] } }))).toBeUndefined()
  expect(openPath(app({ installed: copy }))).toBe("/apps/com.example.notes@10")
  expect(openPath(app({ installed: here }))).toBe("/apps/com.example.notes")
  expect(openPath(app())).toBeUndefined()
  expect(targetUser("main")).toBeUndefined()
  expect(targetUser("new")).toBeUndefined()
  expect(targetUser("10")).toEqual([10])
})

test("a paid app says its price", () => {
  const paid = app({ installable: false, notInstallable: "paid", price: { free: false, amount: "4.99 EUR" } })
  expect(kind(paid)).toMatchObject({ kind: "unavailable", reason: expect.stringContaining("4.99 EUR") })
})
