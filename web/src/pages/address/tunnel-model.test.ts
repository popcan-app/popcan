import { expect, test } from "bun:test"
import type { TunnelOverview } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { namesProblem, noAnswer, tidy, tunnelError, tunnelView } from "./tunnel-model"

const taken = (location: string) => new ApiError(409, "x", [], { code: "taken", errors: [{ location }] })
const view = (st: Partial<TunnelOverview>) => tunnelView({ state: "off", tokenUrl: "", ...st }, 1_000_000)

test("an answer of the server carries its reason and the field, no answer carries none", () => {
  expect(tunnelError(taken("body.panel"))).toEqual({ code: "taken", field: "panel" })
  expect(tunnelError(taken("body.pages"))).toEqual({ code: "taken", field: "pages" })
  expect(tunnelError(new ApiError(409, "x", [], { code: "constructor" }))).toEqual({ code: "other" })
  for (const e of [new ApiError(500, "x"), new Error("x"), null]) expect(tunnelError(e)).toBeUndefined()
})

test("each state has its view, a long wait too", () => {
  expect(view({ state: "unavailable" })).toBe("off")
  expect(view({ state: "working", doing: "connect" })).toBe("making")
  expect(view({ state: "working", doing: "disconnect" })).toBe("removing")
  expect(view({ state: "connecting", since: 990 })).toBe("connecting")
  expect(view({ state: "connecting", since: 700 })).toBe("slow")
  expect(view({ state: "connecting", since: 990, problem: "helper" })).toBe("helper")
  expect(view({ state: "unfinished" })).toBe("unfinished")
})

test("names are single labels and differ", () => {
  expect(tidy(" Popcan ")).toBe("popcan")
  expect(namesProblem("popcan", "pages")).toBeUndefined()
  expect(namesProblem("popcan", "")).toBeUndefined()
  expect(namesProblem("a", "a")).toEqual({ field: "pages", same: true })
  expect(namesProblem("a", "b_c")).toEqual({ field: "pages", same: false })
  for (const bad of ["", "a.b", "-a", "a".repeat(64)])
    expect(namesProblem(bad, "")).toEqual({ field: "panel", same: false })
})

test("an error of Popcan is an answer, silence and Cloudflare's own errors are none", () => {
  expect(noAnswer(new ApiError(500, "no"))).toBe(false)
  expect(noAnswer(new ApiError(530, "no"))).toBe(true)
  expect(noAnswer(new TypeError("no"))).toBe(true)
})
