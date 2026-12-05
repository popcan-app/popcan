import { expect, jest, test } from "bun:test"
import { debounce } from "./use-debounced"

test("debounce calls once with the last arguments and can be cancelled", () => {
  jest.useFakeTimers()
  const got: number[] = []
  const d = debounce((n: number) => got.push(n), 100)
  d(1)
  d(2)
  jest.advanceTimersByTime(99)
  expect(got).toEqual([])
  jest.advanceTimersByTime(1)
  expect(got).toEqual([2])
  d(3)
  d.cancel()
  jest.advanceTimersByTime(500)
  expect(got).toEqual([2])
  jest.useRealTimers()
})
