import { expect, test } from "bun:test"
import { PARALLEL_CHOICES, parallelOptions } from "./parallel-model"

test("auto names what the server allows and the numbers stay as they are", () => {
  const options = parallelOptions(3, { auto: (n) => `Auto (${n})` })
  expect(options.map(([v]) => v)).toEqual([...PARALLEL_CHOICES])
  expect(options[0]).toEqual(["auto", "Auto (3)"])
  expect(options.slice(1).every(([v, label]) => v === label)).toBe(true)
})

test("before the server answers auto counts nothing", () => {
  expect(parallelOptions(undefined, { auto: (n) => String(n) })[0]).toEqual(["auto", "0"])
})
