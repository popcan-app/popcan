import { describe, expect, test } from "bun:test"
import { ApiError } from "../../api/request"
import { errText, isStale, ruleProblems } from "./errors"

describe("error texts", () => {
  test("only a stale version says that something changed in another window", () => {
    expect(errText(new ApiError(409, "stale"))).toContain("another window")
    expect(errText(new ApiError(409, "duplicate-key"))).toBe(
      "Another VPN connection already uses this config's private key.",
    )
    expect(errText(new ApiError(409, "something else"))).not.toContain("another window")
    expect(isStale(new ApiError(409, "stale"))).toBe(true)
    expect(isStale(new ApiError(409, "duplicate-key"))).toBe(false)
    expect(isStale(new Error("stale"))).toBe(false)
  })

  test("server codes and browser messages are not shown raw", () => {
    for (const code of [
      "exit-unavailable",
      "routing: invalid WireGuard config",
      "routing: invalid DNS settings",
      "network: invalid name",
      "network: invalid exit",
      "network: limit reached",
      "no such connection",
      "invalid rules",
      "internal error",
    ]) {
      const text = errText(new ApiError(422, code))
      expect(text).not.toContain(code)
      expect(text).not.toContain("internetp.")
    }
    expect(errText(new TypeError("Failed to fetch"))).toBe("Something went wrong. Try again.")
    expect(errText(new Error("A translated text"))).toBe("A translated text")
    expect(errText(undefined)).toBe("Something went wrong. Try again.")
  })
})

const refused = (...locations: string[]) =>
  new ApiError(
    422,
    "invalid rules",
    locations.map((location) => ({ location, message: "invalid" })),
  )

describe("refused rules", () => {
  test("the conditions of the saved rule are marked", () => {
    const p = ruleProblems(refused("body.rules[2].conditions[1].value", "body.rules[2].conditions[0].kind"), 2)
    expect(p.conditions).toEqual([0, 1])
    expect(p.text).toContain("marked")
  })

  test("a problem in another rule names that rule", () => {
    const p = ruleProblems(refused("body.rules[0].conditions[0].value"), 2)
    expect(p.conditions).toEqual([])
    expect(p.text).toContain("Rule 1")
  })

  test("other errors keep their text", () => {
    const stale = new ApiError(409, "stale")
    expect(ruleProblems(stale, 0)).toEqual({ conditions: [], text: errText(stale) })
    expect(ruleProblems(refused("body.rules"), 0).text).toBe(errText(refused()))
    expect(ruleProblems(refused(`body.rules[${"9".repeat(400)}].id`), 0).text).toBe(errText(refused()))
  })
})
