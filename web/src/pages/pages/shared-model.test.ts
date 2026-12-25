import { expect, test } from "bun:test"
import type { SharedPage } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { onReturn } from "./preview"
import {
  acceptedOf,
  failedAs,
  goodPath,
  linkInput,
  newLink,
  noTimesFor,
  rightsOf,
  shareState,
  takenNames,
  throughTunnel,
  waitingOf,
  wantedOf,
  withKind,
} from "./shared-model"

const page: SharedPage = {
  name: "poll",
  title: "Which day?",
  version: "v1",
  built: 1,
  shared: [],
  functions: [],
  accepted: [],
  acceptedUnasked: [],
  newNeeds: [],
  newHosts: [],
  newMutates: [],
  ask: false,
  newFunctions: [],
  unasked: [],
  newUnasked: [],
  secretFields: false,
  newSecret: false,
  previewed: true,
  changed: false,
  cannotSend: false,
  links: [],
}

const ids = (rights: ReturnType<typeof rightsOf>) => rights.map((r) => r.id)

test("the rights are those strangers use, in plain words and in one order", () => {
  const vote = { name: "vote", needs: ["mail.send", "db"], hosts: [], mutates: true, sends: false }
  const look = { name: "look", needs: ["net", "db"], hosts: ["api.example.com"], mutates: false, sends: false }
  expect(rightsOf(page)).toEqual([])
  expect(ids(rightsOf({ ...page, functions: [vote, look] }))).toEqual(["data", "mail", "sites"])
  expect(rightsOf({ ...page, functions: [look] }).at(-1)?.hosts).toEqual(["api.example.com"])
  expect(ids(rightsOf({ ...page, functions: [{ ...look, needs: ["later.thing"], hosts: [] }] }))).toEqual([
    "later.thing",
  ])
})

test("bookings that nobody confirms are named instead of the usual ones", () => {
  const book = { name: "book", needs: ["calendar.book"], hosts: [], mutates: true, sends: false }
  expect(ids(rightsOf({ ...page, functions: [book] }))).toEqual(["book"])
  const [right] = rightsOf({ ...page, functions: [book], unasked: ["talk"] })
  expect(right?.id).toBe("unasked")
  expect(right?.detail).toContain("talk")
})

test("what a waiting version wants stands apart from what it has", () => {
  const vote = { name: "vote", needs: ["db", "mail.send"], hosts: [], mutates: true, sends: false }
  const waits = { ...page, published: 5, waiting: "rights" as const, functions: [vote] }
  expect(ids(wantedOf({ ...waits, newNeeds: ["mail.send"] }))).toEqual(["mail"])
  const sms = { ...vote, needs: ["sms.send"] }
  expect(ids(acceptedOf({ ...waits, newNeeds: ["mail.send"], accepted: [sms] }))).toEqual(["sms"])
  expect(ids(wantedOf({ ...waits, newMutates: ["vote"], newFunctions: ["vote", "look"] }))).toEqual([
    "changes",
    "starts",
  ])
  expect(ids(wantedOf({ ...waits, newSecret: true }))).toEqual(["secret"])
})

test("a private page waits for nothing", () => {
  expect(waitingOf({ ...page, waiting: "update" })).toBeUndefined()
  expect(waitingOf({ ...page, waiting: "update", published: 5 })).toBe("update")
})

test("a new link gets a free name", () => {
  const link = { id: "pl_1", kind: "readable" as const, url: "https://pages.example/poll", created: 1, ended: false }
  expect(takenNames([{ ...page, links: [link, { ...link, url: "https://pages.example/old", ended: true }] }])).toEqual([
    "poll",
  ])
  expect(newLink(page, ["poll", "poll-2"]).path).toBe("poll-3")
})

test("only a connected tunnel for the address of the pages hides the server", () => {
  const tunnel = { state: "connected", pages: "me.cans.page" }
  expect(throughTunnel("https://me.cans.page", tunnel)).toBe(true)
  expect(throughTunnel("https://pages.example", tunnel)).toBe(false)
  expect(throughTunnel("https://me.cans.page", { ...tunnel, state: "off" })).toBe(false)
  expect(throughTunnel(undefined, tunnel)).toBe(false)
})

test("a page for bookings says when its visitors see no free times", () => {
  const free = { name: "free", needs: ["calendar.free"], hosts: [], mutates: false, sends: false }
  const booking = { ...page, functions: [free] }
  expect(noTimesFor(booking, { gap: "unread", calendars: [] })).toBe("unread")
  expect(noTimesFor(booking, { calendars: [] })).toBeUndefined()
  expect(noTimesFor(page, { gap: "unread", calendars: [] })).toBeUndefined()
  expect(noTimesFor(booking, { gap: "full", crowded: ["page:poll"], calendars: [] })).toBe("full")
  expect(noTimesFor(booking, { gap: "full", crowded: ["page:other"], calendars: [] })).toBeUndefined()
  expect(noTimesFor(booking, { gap: "full", calendars: [] })).toBe("full")
})

test("the list is read again once when the owner comes back from the preview", () => {
  const target = new EventTarget()
  let reads = 0
  onReturn(() => reads++, target)
  expect(reads).toBe(0)
  target.dispatchEvent(new Event("focus"))
  target.dispatchEvent(new Event("focus"))
  expect(reads).toBe(1)
})

test("a link starts as a secret one for a week, and a readable one has no end", () => {
  const draft = newLink(page)
  expect(linkInput(draft)).toEqual({ kind: "secret", days: 7 })
  const named = withKind(draft, "readable")
  expect(linkInput(named)).toEqual({ kind: "readable", path: "poll", days: 0 })
  expect(linkInput({ ...named, path: "A b" })).toBeUndefined()
  expect(withKind({ ...draft, days: 30 }, "secret").days).toBe(30)
})

test("names a link may have", () => {
  for (const good of ["ab", "which-day", "2026"]) expect(goodPath(good)).toBe(true)
  for (const bad of ["", "s", "p", "-a", "A", "a/b", "a.b", "a".repeat(49)]) expect(goodPath(bad)).toBe(false)
})

test("a page is public only while a link works", () => {
  const link = { id: "pl_1", kind: "secret" as const, created: 1, ended: true }
  expect(shareState(page)).toBe("private")
  expect(shareState({ ...page, published: 5, links: [link] })).toBe("noLink")
  expect(shareState({ ...page, published: 5, links: [link, { ...link, ended: false }] })).toBe("public")
})

test("the server's codes are told apart", () => {
  const e = new ApiError(409, "taken", [], { code: "taken" })
  expect(failedAs(e, "taken")).toBe(true)
  expect(failedAs(e, "changed")).toBe(false)
  expect(failedAs(new Error("taken"), "taken")).toBe(false)
})
