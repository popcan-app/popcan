import { expect, test } from "bun:test"
import { SESSION_WARN_S, sessionEnd } from "./session-end"

test("the sign-in warns in its last minutes and says when it is over", () => {
  const now = 1_000_000_000
  expect(sessionEnd(undefined, now)).toBe("far")
  expect(sessionEnd(now / 1000 + SESSION_WARN_S + 1, now)).toBe("far")
  expect(sessionEnd(now / 1000 + SESSION_WARN_S, now)).toBe("near")
  expect(sessionEnd(now / 1000, now)).toBe("over")
})
