import { expect, test } from "bun:test"
import { formText } from "./form"

test("formText returns strings only", () => {
  const f = new FormData()
  f.set("a", "x")
  f.set("b", new Blob(["y"]))
  expect(formText(f, "a")).toBe("x")
  expect(formText(f, "b")).toBe("")
  expect(formText(f, "missing")).toBe("")
})
