import { expect, test } from "bun:test"
import { ApiError } from "../api/request"
import { namesOk, tidy, tunnelError, tunnelSummary } from "./settings-tunnel-model"

test("an answer's code picks the words, anything else the common ones", () => {
  expect(tunnelError(new ApiError(409, "x", [], { code: "taken" }))).toBe("settings.network.tunnel.error.taken")
  for (const e of [new ApiError(500, "x"), new ApiError(409, "x", [], { code: "constructor" }), new Error("x"), null])
    expect(tunnelError(e)).toBe("settings.network.tunnel.error.other")
})

test("each state has its words", () => {
  const tokenUrl = "https://dash.cloudflare.com/"
  expect(tunnelSummary({ state: "off", tokenUrl })).toBeUndefined()
  expect(tunnelSummary({ state: "connected", tokenUrl })).toEqual({
    key: "settings.network.tunnel.state.connected",
    bad: false,
  })
  expect(tunnelSummary({ state: "connecting", problem: "helper", tokenUrl })?.bad).toBe(true)
  expect(tunnelSummary({ state: "unfinished", tokenUrl })?.bad).toBe(true)
})

test("names are single labels and differ", () => {
  expect(tidy(" Popcan ")).toBe("popcan")
  expect(namesOk("popcan", "pages")).toBe(true)
  expect(namesOk("popcan", "")).toBe(true)
  for (const [a, b] of [
    ["", ""],
    ["a.b", ""],
    ["a", "a"],
    ["-a", ""],
    ["a", "b_c"],
    ["a".repeat(64), ""],
  ] as const)
    expect(namesOk(a, b)).toBe(false)
})
