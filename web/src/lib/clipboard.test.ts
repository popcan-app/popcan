import { expect, test } from "bun:test"
import { copier } from "./clipboard"

test("there is no copying where the browser gives no clipboard", () => {
  expect(copier({ isSecureContext: false })).toBeUndefined()
  expect(copier({ isSecureContext: true })).toBeUndefined()
  expect(copier({ isSecureContext: false, clipboard: { writeText: () => Promise.resolve() } })).toBeUndefined()
})

test("copying answers whether it worked and never throws", async () => {
  const wrote: string[] = []
  const ok = copier({ isSecureContext: true, clipboard: { writeText: (s) => (wrote.push(s), Promise.resolve()) } })
  expect(await ok?.("a")).toBe(true)
  expect(wrote).toEqual(["a"])
  const refused = copier({ isSecureContext: true, clipboard: { writeText: () => Promise.reject(new Error("denied")) } })
  expect(await refused?.("b")).toBe(false)
})
