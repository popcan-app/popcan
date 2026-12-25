import { expect, test } from "bun:test"
import type { AppRow } from "../api/api.gen"
import { displayPath, PHONE_PAGES, phonePath, phoneViewOf } from "./phone-view"

test("addresses of the phone and back", () => {
  expect(phoneViewOf("/phone")).toEqual({ kind: "part", part: "main", display: undefined })
  expect(phoneViewOf("/phone/")).toEqual({ kind: "part", part: "main", display: undefined })
  expect(phoneViewOf("/phone?display=3")).toEqual({ kind: "display", display: 3 })
  expect(phoneViewOf("/phone?display=x")).toEqual({ kind: "part", part: "main", display: undefined })
  for (const part of PHONE_PAGES) expect(phoneViewOf(phonePath(part, 4))).toEqual({ kind: "part", part, display: 4 })
  expect(phoneViewOf("/phone/screen/")).toEqual({ kind: "part", part: "screen", display: undefined })
  expect(phoneViewOf("/phone/else")).toEqual({ kind: "part", part: "main", display: undefined })
})

test("a display leads to the app on it, else to the phone's screen", () => {
  const apps = [{ app: "com.example.notes" }, { app: "com.example.shop", use: { display: 2 } }] as unknown as AppRow[]
  expect(displayPath({ apps }, 2)).toBe("/apps/com.example.shop")
  expect(displayPath({ apps }, 0)).toBe("/phone/screen?display=0")
})
