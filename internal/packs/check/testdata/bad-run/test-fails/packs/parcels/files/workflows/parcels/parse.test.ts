import { expect, test } from "popcan/test"
import { count } from "./index"
import { open } from "./parse"

test("leaves out what arrived", () => {
  expect(open([{ id: "a", state: "arrived" }])).toEqual([])
})

test("counts nothing at first", async () => {
  expect(await count({})).toBe(1)
})
