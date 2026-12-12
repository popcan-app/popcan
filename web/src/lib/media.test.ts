import { expect, test } from "bun:test"
import { mediaSrc } from "./media"

const id = "a".repeat(64)

test.each([
  [`asset:${id}`, `/media/${id}`],
  [undefined, undefined],
  ["", undefined],
  [id, undefined],
  [`asset:${id.toUpperCase()}`, undefined],
  [`asset:${id}x`, undefined],
  [`asset:../${id}`, undefined],
  ["https://example.com/a.png", undefined],
  [`javascript:asset:${id}`, undefined],
])("%p is served from %p", (ref, want) => {
  expect(mediaSrc(ref)).toBe(want)
})

test("a sharpened picture gets its own address", () => {
  expect(mediaSrc(`asset:${id}`, true)).toBe(`/media/${id}?v=sharp`)
  expect(mediaSrc(id, true)).toBeUndefined()
})
