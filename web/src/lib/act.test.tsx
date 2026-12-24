import { expect, test } from "bun:test"
import { ApiError } from "../api/request"
import { attempts, copyText, errorText } from "./act"

test("an error is told in the server's words when it has some, never in the browser's", () => {
  expect(errorText(new ApiError(409, "the phone is off"))).toBe("the phone is off")
  expect(errorText(new ApiError(403, "statement not allowed"))).toBe("statement not allowed")
  for (const e of [
    new ApiError(500, "internal error"),
    new ApiError(0, "network error"),
    new TypeError("Failed to fetch"),
    new SyntaxError("Unexpected token <"),
    new DOMException("signal timed out", "TimeoutError"),
    "text",
  ])
    expect(errorText(e)).toBe("That did not work. Try again.")
  expect(errorText(new Error("Said by Popcan"))).toBe("Said by Popcan")
})

test("a failure shows until the next attempt starts", async () => {
  const a = attempts()
  let changes = 0
  const stop = a.subscribe(() => changes++)
  expect(await a.attempt(() => Promise.reject(new ApiError(409, "busy")))).toBe(false)
  expect(a.snapshot()).toEqual({ text: "busy" })
  expect(await a.attempt(() => Promise.resolve())).toBe(true)
  expect(a.snapshot()).toBeUndefined()
  expect(changes).toBe(2)
  stop()
  await a.attempt(() => Promise.reject(new Error("x")))
  expect(changes).toBe(2)
})

test("an attempt that throws before it asks fails like any other", async () => {
  const a = attempts()
  expect(
    await a.attempt(() => {
      throw new Error("at once")
    }),
  ).toBe(false)
  expect(a.snapshot()?.text).toBe("at once")
})

test("a failure is told although a later attempt went well", async () => {
  const a = attempts()
  const slow = Promise.withResolvers<void>()
  const first = a.attempt(() => slow.promise)
  await a.attempt(() => Promise.resolve())
  slow.reject(new Error("late"))
  await first
  expect(a.snapshot()?.text).toBe("late")
})

test("a sign-in that is too old is asked for, then everything runs again", async () => {
  const a = attempts()
  let fresh = false
  const done: string[] = []
  const run = async () => {
    if (!fresh) throw new ApiError(428, "sign in again")
    done.push("saved")
  }
  expect(await a.attempt(run)).toBe(false)
  const { text, again } = a.snapshot() ?? {}
  expect(text).toBeUndefined()
  fresh = true
  a.clear()
  again?.()
  await Promise.resolve()
  expect(done).toEqual(["saved"])
})

test("copying fails aloud where the browser has no clipboard or refuses", async () => {
  const refuses = { isSecureContext: true, clipboard: { writeText: () => Promise.reject(new Error("no")) } }
  for (const place of [{ isSecureContext: false }, refuses]) {
    const e = await copyText("x", place).then(
      () => undefined,
      (err: unknown) => err,
    )
    expect(errorText(e)).toContain("copy it yourself")
  }
  const said: string[] = []
  const works = { isSecureContext: true, clipboard: { writeText: async (s: string) => void said.push(s) } }
  await copyText("x", works)
  expect(said).toEqual(["x"])
})
