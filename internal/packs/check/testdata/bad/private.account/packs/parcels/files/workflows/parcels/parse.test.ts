import { expect, test } from "popcan/test"
import { count } from "./index"
import { open } from "./parse"

test("leaves out what arrived", () => {
  expect(open([{ id: "DE44 5001 0517 5407 3249 31", state: "arrived" }])).toEqual([])
})

test("counts nothing at first", async () => {
  expect(await count({})).toBe(0)
})
