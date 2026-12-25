import { expect, test } from "bun:test"
import { valueRows, valuesOf, valuesText, writeValue, type ValueRow } from "./task-values-model"

const row = (id: number, name: string, text: string): ValueRow => ({ id, name, text })

test("what the server has comes back as it was, whatever its kind", () => {
  const params = { city: "Riga", days: 3, loud: true, code: "20", none: null, list: [1, "a"], long: "a\nb", empty: "" }
  expect(valuesOf(valueRows(params))).toEqual({ ok: true, value: params })
  const typed = valueRows(params).map(({ id, name, text }) => ({ id, name, text }))
  expect(valuesOf(typed)).toEqual({ ok: true, value: params })
})

test("a text that reads as a number stands in quotes", () => {
  expect(writeValue("20")).toBe('"20"')
  expect(writeValue(20)).toBe("20")
  expect(writeValue("Riga")).toBe("Riga")
})

test("numbers are read as numbers, but not those that would lose digits", () => {
  expect(valuesOf([row(0, "a", "1.50"), row(1, "b", "12345678901234567890"), row(2, "c", "1e999")])).toEqual({
    ok: true,
    value: { a: 1.5, b: "12345678901234567890", c: "1e999" },
  })
})

test("empty rows go, and none at all is no parameters", () => {
  expect(valuesOf([])).toEqual({ ok: true, value: undefined })
  expect(valuesOf([row(0, " ", ""), row(1, " city ", "Riga")])).toEqual({ ok: true, value: { city: "Riga" } })
})

test("a name that is missing or there twice, and too much text, are said", () => {
  expect(valuesOf([row(0, "", "Riga")])).toEqual({ ok: false, error: "Give every value a name." })
  expect(valuesOf([row(0, "a", "1"), row(1, "a ", "2")]).ok).toBe(false)
  expect(valuesOf([row(0, "a", "x".repeat(8000))]).ok).toBe(false)
})

test("a name of an object's own parts is a name like others", () => {
  const got = valuesOf([row(0, "__proto__", "1"), row(1, "constructor", "2")])
  expect(got.ok && JSON.stringify(got.value)).toBe('{"__proto__":1,"constructor":2}')
})

test("the values in one line", () => {
  expect(valuesText({ city: "Riga", days: 3 })).toBe("city Riga, days 3")
  expect(valuesText(["Riga", 3])).toBe('["Riga",3]')
  expect(valuesText({})).toBe("No values for the skill")
  expect(valuesText(undefined)).toBe("No values for the skill")
})
