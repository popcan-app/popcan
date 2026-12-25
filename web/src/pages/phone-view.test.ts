import { expect, test } from "bun:test"
import { PHONE_PAGES, phonePath, phoneViewOf } from "./phone-view"

test("addresses of the phone and back", () => {
  expect(phoneViewOf("/phone")).toEqual({ part: "main", display: undefined })
  expect(phoneViewOf("/phone/")).toEqual({ part: "main", display: undefined })
  expect(phoneViewOf("/phone?display=x")).toEqual({ part: "main", display: undefined })
  for (const part of PHONE_PAGES) expect(phoneViewOf(phonePath(part, 4))).toEqual({ part, display: 4 })
  expect(phoneViewOf("/phone/screen/")).toEqual({ part: "screen", display: undefined })
  expect(phoneViewOf("/phone/else")).toEqual({ part: "main", display: undefined })
})

test("an address with a display chooses that screen on the phone's page", () => {
  expect(phonePath("main", 3)).toBe("/phone?display=3")
  expect(phoneViewOf("/phone?display=3")).toEqual({ part: "main", display: 3 })
})
