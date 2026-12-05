import { expect, test } from "bun:test"
import { testing } from "./webauthn"

test("base64url round trip", () => {
  for (const s of ["", "AQ", "AQID", "_-8", "aGVsbG8gd29ybGQ"]) {
    expect(testing.bufToB64url(testing.b64urlToBuf(s))).toBe(s)
  }
})
