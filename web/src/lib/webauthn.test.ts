import { expect, test } from "bun:test"
import { ApiError } from "../api/request"
import { attempts } from "./act"
import { dismissed, testing, unlessDismissed } from "./webauthn"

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

test("a passkey refused for an old sign-in is made after signing in again, not refused twice", async () => {
  const a = attempts()
  let fresh = false
  let made = 0
  const add = () =>
    unlessDismissed(async () => {
      if (!fresh) throw new ApiError(428, "sign in again")
      made++
    })
  expect(await a.attempt(add)).toBe(false)
  const again = a.snapshot()?.again
  fresh = true
  a.clear()
  again?.()
  await Bun.sleep(0)
  expect(made).toBe(1)
  expect(a.snapshot()).toBeUndefined()
  expect(await a.attempt(() => unlessDismissed(() => Promise.reject(new DOMException("", "AbortError"))))).toBe(true)
})
