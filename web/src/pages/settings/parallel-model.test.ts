import { expect, test } from "bun:test"
import { PARALLEL_CHOICES, parallelOptions } from "./parallel-model"

const labels = { auto: (n: number) => `Auto (${n})`, pending: "Auto" }

test("auto names what the server allows and the numbers stay as they are", () => {
  const options = parallelOptions(3, labels)
  expect(options.map(([v]) => v)).toEqual([...PARALLEL_CHOICES])
  expect(options[0]).toEqual(["auto", "Auto (3)"])
  expect(options.slice(1).every(([v, label]) => v === label)).toBe(true)
})

test("before the server answers auto names no count", () => {
  expect(parallelOptions(undefined, labels)[0]).toEqual(["auto", "Auto"])
  expect(parallelOptions(0, labels)[0]).toEqual(["auto", "Auto"])
})
