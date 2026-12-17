import { expect, test } from "bun:test"
import type { ViewConfigField } from "../api/api.gen"
import { changedSettings, draftOf, settingOf } from "./view-settings"

const field = (kind: ViewConfigField["kind"], value: unknown, name: string = kind): ViewConfigField => ({
  name,
  kind,
  value,
  default: value,
  views: ["home"],
})
const fields = [
  field("text", "a"),
  field("number", 2.5),
  field("switch", true),
  field("list", ["x", "y"]),
  field("other", { a: 1 }),
]

test("what was not touched is not stored", () => {
  expect(changedSettings(fields, {})).toEqual({ values: {}, bad: [] })
  const same = Object.fromEntries(fields.map((f) => [f.name, draftOf(f)]))
  expect(changedSettings(fields, same)).toEqual({ values: {}, bad: [] })
})

test("values keep the kind of the setting", () => {
  expect(changedSettings(fields, { text: "", number: "3,5", switch: false, list: " a \n\nb", other: "x" })).toEqual({
    values: { text: "", number: 3.5, switch: false, list: ["a", "b"] },
    bad: [],
  })
})

test("an empty number is the default and words are no number", () => {
  expect(settingOf(field("number", 1), " ")).toBeNull()
  expect(changedSettings(fields, { number: "soon" })).toEqual({ values: {}, bad: ["number"] })
})

test("a setting named like a member of every object stays a setting", () => {
  expect(changedSettings([field("text", "a", "constructor")], {})).toEqual({ values: {}, bad: [] })
})
