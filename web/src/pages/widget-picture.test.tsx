import { expect, test } from "bun:test"
import { stateOf } from "./widget-picture"

test("the state of an address says when it was used and when it ends", () => {
  const now = Date.UTC(2027, 0, 20, 12)
  const day = 86_400
  const at = now / 1000
  expect(stateOf({ exists: false }, now)).toContain("no address")
  expect(stateOf({ exists: true, created: at }, now)).toBe("It works until you stop it.")
  expect(stateOf({ exists: true, created: at, lapses: at + 30 * day }, now)).toStartWith("Not used yet.")
  expect(stateOf({ exists: true, lastUsed: at - 3 * day, lapses: at + 27 * day }, now)).toMatch(
    /^Last used .+\. It stops working on .+ if nothing asks/,
  )
})
