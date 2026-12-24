import { afterEach, beforeEach, expect, jest, test } from "bun:test"
import { pollWhileShown, watchShown, type Page } from "./page-visible"

beforeEach(() => {
  jest.useFakeTimers()
})
afterEach(() => {
  jest.useRealTimers()
})

function fakePage() {
  let hidden = false
  const watching = new Set<() => void>()
  const page: Page = {
    hidden: () => hidden,
    watch: (f) => {
      watching.add(f)
      return () => watching.delete(f)
    },
  }
  const set = (to: boolean) => {
    hidden = to
    for (const f of watching) f()
  }
  return { page, set, watching }
}

test("a hidden page asks nothing and asks once when it is shown again", () => {
  const p = fakePage()
  let runs = 0
  const stop = pollWhileShown(() => runs++, 1000, p.page)
  jest.advanceTimersByTime(2500)
  expect(runs).toBe(2)
  p.set(true)
  jest.advanceTimersByTime(60_000)
  expect(runs).toBe(2)
  p.set(false)
  jest.advanceTimersByTime(1)
  expect(runs).toBe(3)
  jest.advanceTimersByTime(1000)
  expect(runs).toBe(4)
  stop()
  jest.advanceTimersByTime(5000)
  expect(runs).toBe(4)
  expect(p.watching.size).toBe(0)
})

test("a short look at another tab asks nothing before its time", () => {
  const p = fakePage()
  let runs = 0
  const stop = pollWhileShown(() => runs++, 1000, p.page)
  jest.advanceTimersByTime(300)
  p.set(true)
  jest.advanceTimersByTime(200)
  p.set(false)
  jest.advanceTimersByTime(400)
  expect(runs).toBe(0)
  jest.advanceTimersByTime(100)
  expect(runs).toBe(1)
  stop()
})

test("a run that ends the asking is the last one", () => {
  const p = fakePage()
  let runs = 0
  const stop = pollWhileShown(
    () => {
      runs++
      stop()
    },
    1000,
    p.page,
  )
  jest.advanceTimersByTime(5000)
  expect(runs).toBe(1)
})

test("a page that opens hidden starts to ask when it is shown", () => {
  const p = fakePage()
  p.set(true)
  let runs = 0
  const stop = pollWhileShown(() => runs++, 1000, p.page)
  jest.advanceTimersByTime(5000)
  expect(runs).toBe(0)
  p.set(false)
  jest.advanceTimersByTime(1)
  expect(runs).toBe(1)
  stop()
})

test("a page counts as hidden only after a while, and as shown at once", () => {
  const p = fakePage()
  const told: boolean[] = []
  const stop = watchShown(10_000, (s) => told.push(s), p.page)
  p.set(true)
  jest.advanceTimersByTime(9000)
  p.set(false)
  jest.advanceTimersByTime(20_000)
  expect(told).toEqual([true, true])
  p.set(true)
  jest.advanceTimersByTime(10_000)
  expect(told).toEqual([true, true, false])
  p.set(false)
  expect(told).toEqual([true, true, false, true])
  p.set(true)
  stop()
  jest.advanceTimersByTime(20_000)
  expect(told).toHaveLength(4)
})
