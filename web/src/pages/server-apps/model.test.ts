import { expect, test } from "bun:test"
import { readFileSync } from "node:fs"
import { join } from "node:path"
import { has } from "../../i18n"
import { check, job, serverApp } from "../../testing/server-apps"
import {
  asksName,
  byState,
  canCancel,
  canOpen,
  fitsText,
  changeText,
  doable,
  faultsOf,
  formOf,
  lineText,
  MB,
  nameFits,
  openText,
  phasesOf,
  readOverride,
  remedyOf,
  replaceable,
  roomFor,
  stateText,
  tagOf,
  versionText,
  waitsText,
  wantedOf,
  whyText,
  wishText,
  withName,
  withSettings,
} from "./model"
import { serverAppPath, serverViewOf } from "./paths"

const GB = 2 ** 30

const spec = (file: string) => readFileSync(join(import.meta.dir, "../../../../internal/serverapps/spec", file), "utf8")
const camel = (code: string) => code.replaceAll(/-([a-z])/g, (_, c: string) => c.toUpperCase())
const line = {
  answer: "refused",
  code: "",
  column: 1,
  detail: "",
  file: "compose.yaml",
  line: 1,
  path: "",
  service: "",
}

test("every answer about a line has a sentence", () => {
  const codes = [...spec("line.go").matchAll(/Code = "([a-z-]+)"/g)].map((m) => m[1] ?? "")
  expect(codes.length).toBeGreaterThan(60)
  expect(codes.filter((c) => !has(`serverapps.line.${camel(c)}`))).toEqual([])
  expect(lineText({ ...line, code: "full-rights" })).toBe(
    "The app wants full power over the server. Popcan does not allow it.",
  )
  expect(lineText({ ...line, code: "bad-value", path: "services.web.ports" })).toContain("ports")
  expect(lineText({ ...line, code: "of-tomorrow" })).toBe("Popcan cannot use this line.")
  expect(lineText({ ...line, answer: "dropped", code: "of-tomorrow" })).toBe("Popcan handles this line its own way.")
})

test("every change has a sentence", () => {
  const whats = [...spec("diff.go").matchAll(/What = "([a-z-]+)"/g)].map((m) => m[1] ?? "")
  expect(whats.length).toBeGreaterThan(20)
  expect(whats.filter((w) => !has(`serverapps.change.${camel(w)}`))).toEqual([])
  const change = { what: "memory", service: "web", subject: "", old: String(256 * MB), new: String(512 * MB) }
  const said = changeText({ ...change, weight: "more" })
  expect(said).toContain("web")
  expect(said).not.toContain(String(256 * MB))
})

test("what grows is said as plainly as a wish", () => {
  const change = { service: "web", subject: "photos", weight: "more" }
  expect(changeText({ ...change, what: "shared-folder", old: "read", new: "write" })).toContain("delete")
  expect(changeText({ ...change, what: "shared-folder", old: "", new: "read" })).toStartWith("See the files")
  expect(changeText({ ...change, what: "sign-in", old: "popcan", new: "app" })).toContain("without Popcan's")
  expect(changeText({ ...change, what: "shared-folder", old: "read", new: "" })).not.toContain("See the files")
  expect(changeText({ ...change, what: "other-app", subject: "wiki/db", old: "", new: "wiki/db" })).toStartWith("Reach")
  expect(changeText({ ...change, what: "secret", old: "", new: "given" })).toContain("earlier installation")
  const protection = { ...change, what: "protection", subject: "no-new-privileges", old: "true", new: "false" }
  expect(changeText(protection)).toContain("“web”")
})

test("wishes say who reads and who writes", () => {
  const wish = { code: "shared-folder", service: "web", subject: "photos" }
  expect(wishText({ ...wish, write: false })).toBe("See the files in the shared folder “photos”")
  expect(wishText({ ...wish, write: true })).toContain("delete")
  const open = wishText({ ...wish, code: "open-path", write: true })
  expect(wishText({ ...wish, code: "other-app", write: true })).not.toBe(open)
  expect(wishText({ ...wish, code: "held-secret", write: false })).not.toBe(open)
  expect(wishText({ code: "open-path", service: "web", subject: "/feed", write: false })).toContain("/feed")
})

test("a reason is said plainly, with what is missing", () => {
  expect(whyText("memory", 300 * MB)).toContain("more is needed")
  expect(whyText("memory")).toContain("beside your other apps")
  expect(whyText("disk")).toContain("disk is nearly full")
  expect(whyText("sweep")).toContain("Most likely the fault is in the app")
})

test("a missing name is a question, not a fault", () => {
  const c = check({ app: "", plan: undefined, lines: [{ ...line, code: "missing", detail: "name" }] })
  expect(asksName(c)).toBe(true)
  expect(faultsOf(c)).toEqual([])
  const nested = check({ app: "", lines: [{ ...line, code: "missing", detail: "name", path: "x" }] })
  expect(faultsOf(nested)).toHaveLength(1)
})

test("names", () => {
  expect(["notes", "a", "my-notes-2"].every(nameFits)).toBe(true)
  expect(["", "Notes", "-a", "a-", "a b", "a".repeat(41)].some(nameFits)).toBe(false)
})

test("memory: unknown, nothing left, too little, enough", () => {
  expect(roomFor(100, 0)).toBe("unknown")
  expect(roomFor(100, 1)).toBe("none")
  expect(roomFor(100, 99)).toBe("full")
  expect(roomFor(100, 100)).toBe("fits")
})

test("settings are written into the owner's changes and keep what stands there", () => {
  const before = JSON.stringify({ services: { web: { user: "1000" }, db: { init: true } }, "x-popcan": { icon: "x" } })
  const page = { service: "web", port: 8080, name: "notes", outside: true, signin: "popcan" as const }
  const written = readOverride(withSettings(before, { memory: { web: 64 * MB }, page }))
  expect(written).toEqual({
    services: {
      web: {
        user: "1000",
        mem_limit: `${64 * MB}b`,
        deploy: { resources: { limits: { memory: `${64 * MB}b` } } },
      },
      db: { init: true },
    },
    "x-popcan": { version: 1, icon: "x", web: page },
  })
  expect(withSettings("services:\n  web: {}\n", { memory: {} })).toBeUndefined()
  expect(readOverride(withName("", "other"))).toEqual({ name: "other" })
})

test("the form says only what was changed", () => {
  const { parts, web } = check()
  const form = formOf("notes", parts, web)
  expect(form).toMatchObject({ memory: { web: "256" }, page: true, port: "80", popcan: true })
  expect(wantedOf(form, form)).toEqual({ memory: {} })
  expect(wantedOf({ ...form, memory: { web: "512" } }, form)).toEqual({ memory: { web: 512 * MB } })
  expect(wantedOf({ ...form, memory: { web: "lots" } }, form)).toBeUndefined()
  expect(wantedOf({ ...form, port: "70000" }, form)).toBeUndefined()
  expect(wantedOf({ ...form, popcan: false }, form)?.page).toMatchObject({ signin: "app", port: 80 })
  expect(formOf("notes", parts, undefined)).toMatchObject({ page: false, service: "web", port: "80", name: "notes" })
})

test("what can be done depends on the state, the plan and the work", () => {
  expect(doable({ state: "running", plan: "h" })).toEqual({ start: false, again: false, stop: true, restart: true })
  expect(doable({ state: "starting", plan: "h" })).toEqual({ start: false, again: false, stop: true, restart: true })
  expect(doable({ state: "stopped", plan: "" })).toEqual({ start: false, again: true, stop: false, restart: false })
  expect(doable({ state: "stopped", plan: "h" }).start).toBe(true)
  expect(Object.values(doable({ state: "running", plan: "h", job: job() })).some(Boolean)).toBe(false)
  expect(canCancel(job())).toBe(true)
  expect(canCancel(job({ step: "sweep" }))).toBe(false)
  expect(canCancel(job({ stopping: true }))).toBe(false)
  expect(canCancel(job({ kind: "stop", step: "stop" }))).toBe(false)
  expect(canOpen(serverApp({ address: "" }))).toBe(false)
})

test("a change that did not work is looked at again, not started again", () => {
  const app = { state: "running" as const, plan: "h" }
  expect(remedyOf("registry", app, { kind: "change" })).toBe("page")
  expect(remedyOf("memory", app, { kind: "change" })).toBe("memory")
  expect(remedyOf("unhealthy", { ...app, state: "failing" }, { kind: "change" })).toBe("again")
})

test("another app is offered only for one that does not run by its own fault", () => {
  const failing = { state: "failing" as const }
  for (const code of ["ended", "unhealthy", "prepare", "value"])
    expect(replaceable(code, failing, undefined)).toBe(true)
  for (const code of ["memory", "engine", "away", "secure", "disk"])
    expect(replaceable(code, failing, undefined)).toBe(false)
  expect(replaceable("ended", { state: "running" }, undefined)).toBe(false)
  expect(replaceable("ended", failing, { kind: "update" })).toBe(false)
  expect(replaceable("stop", failing, { kind: "stop" })).toBe(false)
})

test("no sentence about trouble leaves out what to do, or names what only a terminal knows", () => {
  const file = readFileSync(join(import.meta.dir, "../../../vendor/translations/locales/en.ts"), "utf8")
  const texts = file
    .split("\n")
    .filter((l) => /^ {2}"(serverapps\.(why|card|offer|shelf)|settings\.address\.apps)\./.test(l))
  expect(texts.length).toBeGreaterThan(80)
  expect(texts.filter((l) => /_PORTS?\b|popcan-server|\/etc\//.test(l))).toEqual([])
  for (const code of ["ended", "unhealthy", "other"])
    expect(whyText(code)).toMatch(/Try again\. If it happens again, remove the app and take another one\.$/)
})

test("what fits is said from the memory of this server", () => {
  const fits = { memory: 3.8 * GB, small: 2, all: false, tooBig: ["Immich", "Paperless"], enough: 8 * GB }
  expect(fitsText(fits, "en")).toBe(
    "This server has 4 GB of memory, enough for your phone and 2 small apps at once. For Immich and Paperless it should have 8 GB or more.",
  )
  expect(fitsText({ ...fits, small: 1, tooBig: [], enough: 0 }, "en")).toContain("your phone and 1 small app at once.")
  expect(fitsText({ ...fits, small: 0 }, "en")).toContain("your phone needs most of it")
  expect(fitsText({ ...fits, memory: 31.2 * GB, all: true }, "en")).toContain("32 GB of memory. All of these apps fit")
})

test("the list has what waits, what is here and what was kept", () => {
  const apps = [serverApp({ id: "b", title: "B" }), serverApp({ id: "a", title: "A", state: "failing" })]
  const parts = byState([...apps, serverApp({ id: "c", state: "draft" }), serverApp({ id: "d", state: "removed" })])
  expect(parts.here.map((a) => a.id)).toEqual(["a", "b"])
  expect(parts.waiting.map((a) => a.id)).toEqual(["c"])
  expect(parts.removed.map((a) => a.id)).toEqual(["d"])
})

test("addresses", () => {
  expect(serverViewOf("/apps/server")).toEqual({ kind: "list" })
  expect(serverViewOf(serverAppPath("notes", "log"))).toEqual({ kind: "app", app: "notes", part: "log" })
  expect(serverViewOf(serverAppPath("notes"))).toEqual({ kind: "app", app: "notes", part: undefined })
  expect(serverViewOf("/apps/com.example.notes")).toBeUndefined()
})

const ORDER = {
  copy: ["copy", "sweep"],
  restore: ["check", "pull", "bring", "stop", "copy", "swap", "start", "switch", "sweep"],
  update: ["check", "pull", "warm", "prepare", "stop", "copy", "start", "switch", "sweep"],
  downgrade: ["check", "pull", "bring", "stop", "swap", "start", "switch", "sweep"],
  move: ["check", "pull", "prepare", "warm", "stop", "last", "compare", "trial", "switch", "confirm", "sweep"],
  reclaim: ["check", "prepare", "start", "switch", "sweep"],
} as const

test("every step of a job that carries data stands in one phase, in its order", () => {
  for (const [kind, steps] of Object.entries(ORDER)) {
    const of = phasesOf(job({ kind: kind as keyof typeof ORDER, steps: [...steps] }), "Attic").flatMap((p) =>
      p.steps.filter((s) => (steps as readonly string[]).includes(s)),
    )
    expect([kind, of]).toEqual([kind, [...steps]])
  }
})

const stoppable = (kind: keyof typeof ORDER) => ORDER[kind].filter((step) => canCancel(job({ kind, step })))

test("a job that carries data is cancelled until the new side is the true one", () => {
  expect(stoppable("move")).toEqual(["check", "pull", "prepare", "warm", "stop", "last", "compare", "trial"])
  expect(stoppable("update").at(-1)).toBe("start")
  expect(stoppable("reclaim")).toEqual([])
})

const news = (image: string, tag: string, kind?: "same" | "small" | "big") =>
  versionText({ service: "web", image, tag, digest: "", looked: 1, ...(kind && { kind }) })

test("a new version is said by its step, also when only the program behind the name is new", () => {
  expect(tagOf("example.org:5000/a/b")).toBe("")
  expect(tagOf("example.org:5000/a/b:1.2@sha256:ff")).toBe("1.2")
  expect(news("a/b:1.2", "1.3", "small")).toBe("A small step, from 1.2 to 1.3")
  expect(news("a/b:latest", "latest", "same")).toBe("The same version, made anew by its maker")
  expect(news("a/b:1", "")).toBe("Nothing new")
})

test("an app that waits for its turn is still open, and one that is copied is not", () => {
  const update = job({ kind: "update", step: "copy", steps: ["check", "copy", "switch"] })
  expect(openText({ ...update, code: "turn" })).toContain("You can go on using the app")
  expect(openText({ ...update, code: "turn" })).not.toBe(openText(update))
  expect(waitsText({ ...update, code: "turn" })).toContain("making another copy first")
  expect(stateText({ state: "updating", code: "", asks: false })).toBe("Being updated")
  expect(canOpen({ state: "updating", address: "http://192.0.2.1:8101" })).toBe(false)
})
