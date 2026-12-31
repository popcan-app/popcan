import { expect, test } from "bun:test"
import { check, job, listed, moreShelf, offered, plan, serverApp } from "../../testing/server-apps"
import { isPlain } from "./install"
import { asksNothing, findApps, KINDS, kindOf, lackOf, lackText, percentOf, standingOf } from "./shop-model"

const GB = 2 ** 30
const apps = [
  offered(),
  offered({ app: "films", title: "Reel", text: "Shows films.", words: ["cinéma"], replaces: ["Netflix"] }),
  offered({ app: "bank", title: "Budget", category: "life", text: "Counts money.", words: [], replaces: [] }),
  offered({ app: "photo", title: "Photos of old", text: "An archive.", words: [], replaces: [] }),
]
const ids = (query: string, kind = "all") =>
  findApps(apps, query, kindOf(kind), moreShelf().categories).map((a) => a.app)

test("an app is found by its name, what it does, what it replaces and its kind", () => {
  expect(ids("")).toEqual(["album", "films", "bank", "photo"])
  expect(ids("netflix")).toEqual(["films"])
  expect(ids("CINEMA")).toEqual(["films"])
  expect(ids("video")).toEqual(["album", "films", "photo"])
  expect(ids("every device")).toEqual(["album"])
  expect(ids("photos")).toEqual(["photo", "album"])
  expect(ids("nothing of this")).toEqual([])
})

test("a kind holds its categories, and an unknown one is all of them", () => {
  expect(ids("", "home")).toEqual(["bank"])
  expect(ids("photos", "home")).toEqual([])
  expect(kindOf("else")).toBe("all")
  expect(kindOf(null)).toBe("all")
})

test("every category of the shop has a kind", () => {
  const all = ["media", "music", "notes", "reading", "files", "downloads", "home", "life", "passwords", "games", "work"]
  for (const category of [...all, "ai"])
    expect(KINDS.slice(1).filter((k) => findApps([offered({ category })], "", k).length > 0)).toHaveLength(1)
})

test("what an app lacks is said with numbers where they are known", () => {
  expect(lackOf(offered({ broken: true, missing: ["memory"] }), false)).toBe("broken")
  expect(lackOf(offered({ missing: ["memory", "secure"] }), false)).toBe("secure")
  expect(lackOf(offered({ missing: ["memory"] }), true)).toBeUndefined()
  expect(lackOf(offered(), false)).toBeUndefined()
  const room = { memory: GB, disk: 3 * GB }
  expect(lackText(offered(), "memory", room)).toBe("Needs 2.0 GB of memory, 1.0 GB is free")
  expect(lackText(offered(), "disk", room)).toBe("Needs 4.0 GB on the disk, 3.0 GB is free")
  expect(lackText(offered(), "memory", { memory: 0, disk: 0 })).toBe("Not enough memory")
  expect(lackText(listed(), "disk", room)).toBe("Not enough room on the disk")
  expect(lackText(listed(), "processor", room)).toBe("Not made for this server")
})

test("the button of an app follows what it is doing", () => {
  expect(standingOf(undefined)).toBe("none")
  expect(standingOf(serverApp())).toBe("open")
  expect(standingOf(serverApp({ newer: true }))).toBe("update")
  expect(standingOf(serverApp({ newer: true, state: "stopped" }))).toBe("look")
  expect(standingOf(serverApp({ job: job() }))).toBe("works")
  expect(standingOf(serverApp({ job: job({ status: "failed" }), state: "draft" }))).toBe("look")
})

test("only a download has a number", () => {
  expect(percentOf(job({ bytes: 50, total: 200 }))).toBe(25)
  expect(percentOf(job({ bytes: 300, total: 200 }))).toBe(100)
  expect(percentOf(job())).toBeNull()
  expect(percentOf(job({ step: "start", bytes: 1, total: 2 }))).toBeNull()
})

test("an app is installed at once only when nothing is to be asked or said", () => {
  const wishes = [{ code: "shared-folder", service: "web", subject: "a", write: true }]
  expect(asksNothing(check())).toBe(true)
  for (const more of [
    { plan: undefined },
    { plan: plan({ wishes }) },
    { unanswered: ["ZONE"] },
    { secrets: [{ name: "KEY", ask: "Which key?", given: false }] },
    { room: { disk: GB, memory: 2 ** 20 } },
  ])
    expect(asksNothing(check(more))).toBe(false)
})

test("an update is made at once only when it is small and asks for nothing", () => {
  const version = { service: "web", image: "a:1", tag: "2", digest: "", looked: 1 }
  const risk = { what: "database-version", service: "db", subject: "", old: "1", new: "2", weight: "risk" as const }
  expect(isPlain({ alone: false, include: [], versions: [version], plan: plan() })).toBe(true)
  expect(isPlain({ alone: false, include: [], versions: [version] })).toBe(false)
  expect(isPlain({ alone: false, include: [], versions: [{ ...version, kind: "big" }], plan: plan() })).toBe(false)
  expect(isPlain({ alone: false, include: [], versions: [version], plan: plan({ changes: [risk] }) })).toBe(false)
  expect(isPlain({ alone: false, include: [], misfit: "parts", versions: [version], plan: plan() })).toBe(false)
  expect(isPlain(undefined)).toBe(false)
})
