import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import type { PhoneCalendars, SharedPage } from "../api/api.gen"
import { ApiError } from "../api/request"
import { CannotSend, LookFirst, onReturn, PublishWarning, SharedPageCard } from "./shared-pages"
import {
  failedAs,
  goodPath,
  linkInput,
  newLink,
  noTimesFor,
  pageRights,
  shareState,
  withKind,
} from "./shared-pages-model"

const page: SharedPage = {
  name: "poll",
  title: "Which day?",
  version: "v1",
  built: 1,
  shared: [],
  functions: [],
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

const draw = (p: SharedPage, address = true) =>
  renderToStaticMarkup(
    <SharedPageCard page={p} address={address} onShare={() => undefined} onChanged={() => undefined} />,
  )

test("the warning names what both halves hold and what strangers can do", () => {
  const plain = renderToStaticMarkup(<PublishWarning page={page} />)
  expect(plain).toContain("open to strangers")
  expect(plain).toContain("Every visitor can read this code")
  expect(plain).not.toContain("can call")
  expect(plain).not.toContain("both use")
  const full = renderToStaticMarkup(
    <PublishWarning
      page={{
        ...page,
        shared: ["days", "owner"],
        functions: [{ name: "vote", needs: ["db", "net"], hosts: ["api.example.com"], mutates: true, sends: false }],
        newNeeds: ["net"],
        newHosts: ["api.example.com"],
        newMutates: ["vote"],
        published: 5,
      }}
    />,
  )
  expect(full).toContain("days, owner")
  expect(full).toContain("Every visitor can call this server function")
  expect(full).toContain("Connect to api.example.com")
  expect(full).toContain("Keep its own database")
  expect(full).toContain("vote")
  expect(full).toContain("Change data with vote")
  expect(full).toContain("changed version")
})

const labels = (p: SharedPage) => Object.values(pageRights(p)).map((l) => l.map((i) => i.id))

test("new rights stand apart from those the owner accepted", () => {
  const fn = { name: "vote", needs: ["db", "mail.send"], hosts: [], mutates: true, sends: false }
  expect(labels({ ...page, functions: [fn] })).toEqual([["need:db", "need:mail.send", "changes:vote"], [], []])
  expect(labels({ ...page, functions: [fn], published: 5, newNeeds: ["mail.send"] })).toEqual([
    ["need:mail.send"],
    [],
    ["need:db", "changes:vote"],
  ])
  const add = { name: "add", needs: ["db"], hosts: [], mutates: true, sends: false }
  const look = { ...add, name: "look", mutates: false }
  expect(labels({ ...page, functions: [fn, add, look], published: 5, newMutates: ["add"] })).toEqual([
    ["changes:add"],
    [],
    ["need:db", "need:mail.send", "changes:vote"],
  ])
})

test("bookings that nobody confirms are named, new ones apart", () => {
  expect(labels({ ...page, unasked: ["talk"] })).toEqual([["unasked:talk"], [], []])
  const both = { ...page, published: 5, unasked: ["talk", "visit"], newUnasked: ["visit"] }
  expect(labels(both)).toEqual([["unasked:visit"], [], ["unasked:talk"]])
})

test("a function that only sends is told apart from one that changes data", () => {
  const contact = { name: "write", needs: ["mail.send"], hosts: [], mutates: true, sends: true }
  expect(labels({ ...page, functions: [contact] })).toEqual([["need:mail.send", "sends:write"], [], []])
  const drawn = renderToStaticMarkup(<PublishWarning page={{ ...page, functions: [contact] }} />)
  expect(drawn).toContain("Send messages with write")
  expect(drawn).not.toContain("Change data with write")
})

test("publishing starts with a look at the preview", () => {
  const drawn = renderToStaticMarkup(<LookFirst page={page} onLooked={() => undefined} />)
  expect(drawn).toContain("Open the preview first")
  expect(drawn).not.toContain("do not run in the preview")
})

test("a page that cannot send says so on its card and before it is published", () => {
  const words = "each such call fails"
  expect(draw(page)).not.toContain(words)
  expect(draw({ ...page, cannotSend: true })).toContain(words)
  expect(renderToStaticMarkup(<CannotSend page={{ ...page, cannotSend: true }} />)).toContain("Up to a daily limit")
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

test("a card offers what fits its state", () => {
  const fresh = draw(page)
  expect(fresh).toContain("Private")
  expect(fresh).not.toContain("Stop sharing")
  expect(fresh).not.toContain('disabled=""')
  expect(draw(page, false)).toContain('disabled=""')
  const live = draw({
    ...page,
    published: 5,
    links: [
      { id: "pl_1", kind: "readable", url: "https://pages.example/poll", created: 1, ended: false },
      { id: "pl_2", kind: "secret", created: 1, ended: false },
    ],
  })
  expect(live).toContain("https://pages.example/poll")
  expect(live).toContain("Secret link")
  expect(live).toContain("Stop sharing")
  expect(live).not.toContain("Publish changes")
  expect(draw({ ...page, published: 5, changed: true })).toContain("Publish changes")
})

test("the server's codes are told apart", () => {
  const e = new ApiError(409, "taken", [], { code: "taken" })
  expect(failedAs(e, "taken")).toBe(true)
  expect(failedAs(e, "changed")).toBe(false)
  expect(failedAs(new Error("taken"), "taken")).toBe(false)
})

const bookingCard = (p: SharedPage, phone: PhoneCalendars) =>
  renderToStaticMarkup(
    <SharedPageCard
      page={p}
      address
      noTimes={noTimesFor(p, phone)}
      onShare={() => undefined}
      onChanged={() => undefined}
    />,
  )

test("a page for bookings says when its visitors see no free times", () => {
  const booking = {
    ...page,
    functions: [{ name: "free", needs: ["calendar.free"], hosts: [], mutates: false, sends: false }],
  }
  const none = "Visitors see no free times"
  expect(bookingCard(booking, { gap: "unread", calendars: [] })).toContain(none)
  expect(bookingCard(booking, { calendars: [] })).not.toContain(none)
  expect(bookingCard(page, { gap: "unread", calendars: [] })).not.toContain(none)
  const tooMany = "more calendars or events than Popcan can read"
  expect(bookingCard(booking, { gap: "full", crowded: [`page:${page.name}`], calendars: [] })).toContain(tooMany)
  expect(bookingCard(booking, { gap: "full", crowded: ["page:other"], calendars: [] })).not.toContain(tooMany)
  expect(bookingCard(booking, { gap: "full", calendars: [] })).toContain(tooMany)
})
