import { expect, test } from "bun:test"
import type { BrowserSession } from "../api/api.gen"
import { ApiError } from "../api/request"
import { keepOptions, keepRequest, keepValue, madeBy, nameOf, problem, unused } from "./browser-sessions-model"

const session = (over: Partial<BrowserSession> = {}): BrowserSession => ({
  id: "s_1",
  name: "work",
  shared: false,
  keep: "days",
  days: 30,
  byOwner: false,
  inUse: false,
  removing: false,
  known: true,
  bytes: 1,
  sites: [],
  pages: [],
  ...over,
})

const values = (s: BrowserSession) => keepOptions(s).map((o) => o.value)
const refused = (code: string) => problem(new ApiError(409, "raw", [], { code }), "work")

test("the shared session has a name of its own, and a maker is said by what it is", () => {
  expect(nameOf(session({ shared: true, name: "" }))).toBe("Shared session")
  expect(nameOf(session())).toBe("work")
  expect(madeBy(session())).toBe("")
  expect(madeBy(session({ madeBy: { kind: "skill", id: "shop", name: "shop" } }))).toBe("Skill shop")
  expect(madeBy(session({ madeBy: { kind: "chat", id: "c1", name: "Orders" } }))).toBe("Chat: Orders")
  expect(madeBy(session({ madeBy: { kind: "task", id: "t1", name: "" } }))).toBe("A task")
  expect(madeBy(session({ madeBy: { kind: "client", id: "tok", name: "" } }))).toBe("A linked program")
})

test("the time a session has now is always one of the choices", () => {
  expect(values(session())).toEqual(["7", "30", "90", "365", "always"])
  expect(values(session({ days: 12 }))).toEqual(["7", "12", "30", "90", "365", "always"])
  expect(values(session({ keep: "run", days: undefined }))[0]).toBe("run")
  expect(keepValue(session({ days: 12 }))).toBe("12")
  expect(keepValue(session({ keep: "always", days: undefined }))).toBe("always")
  expect(keepRequest("always")).toEqual({ always: true })
  expect(keepRequest("90")).toEqual({ days: 90 })
  expect(keepRequest("run")).toBeUndefined()
})

test("only what nothing uses is unused", () => {
  const page = { id: "p", title: "", url: "https://shop.example/", shown: false }
  const all = [
    session({ id: "shared", shared: true }),
    session({ id: "idle" }),
    session({ id: "busy", inUse: true }),
    session({ id: "kept", keep: "always" }),
    session({ id: "open", pages: [page] }),
    session({ id: "shown", pages: [page, { ...page, shown: true }] }),
    session({ id: "going", removing: true }),
  ]
  expect(unused(all).map((s) => s.id)).toEqual(["idle", "open"])
})

test("a refusal is said in words of the panel", () => {
  expect(refused("in-use")).toContain("work is in use")
  expect(refused("name-taken")).toContain("named work")
  for (const code of ["phone-off", "phone-old", "unknown"]) expect(refused(code)).not.toBe("raw")
  expect(refused("else")).toBe("raw")
  expect(problem(new Error("plain"), "work")).toBe("plain")
})
