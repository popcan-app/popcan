import { expect, test } from "bun:test"
import { dismissed, testing } from "./webauthn"

test("base64url round trip", () => {
  for (const s of ["", "AQ", "AQID", "_-8", "aGVsbG8gd29ybGQ"]) {
    expect(testing.bufToB64url(testing.b64urlToBuf(s))).toBe(s)
  }
})

test("closing the browser's dialog is no failure, anything else is", () => {
  expect(dismissed(new DOMException("", "NotAllowedError"))).toBe(true)
  expect(dismissed(new DOMException("", "InvalidStateError"))).toBe(false)
  expect(dismissed(new TypeError("Failed to fetch"))).toBe(false)
})
