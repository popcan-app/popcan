import { expect, test } from "bun:test"
import { landed, type QueryState } from "./use-query"

const start: QueryState<string> = { key: "a", loading: true, at: 0 }
const ok = (data: string) => ({ data })
const bad = (text: string) => ({ error: new Error(text) })

test("a slow answer shows while newer ones are still asked for", () => {
  const first = landed(start, "a", 1, ok("one"))
  expect(first).toEqual({ key: "a", data: "one", loading: false, at: 1 })
  expect(landed(first, "a", 3, ok("three")).data).toBe("three")
})

test("an older answer never replaces a newer one", () => {
  const newer = landed(start, "a", 2, ok("two"))
  expect(landed(newer, "a", 1, ok("one"))).toBe(newer)
  expect(landed(newer, "a", 1, bad("late"))).toBe(newer)
})

test("an answer for another key is dropped", () => {
  expect(landed(start, "b", 1, ok("other"))).toBe(start)
})

test("an error keeps what was there and goes with the next answer", () => {
  const had = landed(start, "a", 1, ok("one"))
  const failed = landed(had, "a", 2, bad("down"))
  expect(failed.data).toBe("one")
  expect(failed.error?.message).toBe("down")
  expect(landed(failed, "a", 3, ok("two")).error).toBeUndefined()
})

test("a failure keeps the time of the answer that still shows", () => {
  const had = landed(start, "a", 1, { data: "one", updated: 1000 })
  expect(landed(had, "a", 2, bad("down")).updated).toBe(1000)
  expect(landed(had, "a", 3, { data: "two", updated: 2000 }).updated).toBe(2000)
})
