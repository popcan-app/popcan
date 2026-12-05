import { expect, test } from "bun:test"
import { resolveLook } from "./look"

test("resolveLook follows the setting, then the system", () => {
  expect(resolveLook("grape", false)).toBe("grape")
  expect(resolveLook("system", true)).toBe("ink")
  expect(resolveLook("system", false)).toBe("milk")
  expect(resolveLook(undefined, true)).toBe("ink")
  expect(resolveLook("unknown", false)).toBe("milk")
})
