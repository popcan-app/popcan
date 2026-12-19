import { expect, test } from "bun:test"
import type { DiskBreakdown } from "../api/api.gen"
import { diskSegments, diskState, showsBreakdown } from "./disk-model"

const GB = 1024 ** 3

function breakdown(over: Partial<DiskBreakdown> = {}): DiskBreakdown {
  return {
    available: true,
    source: "phone",
    total: 20 * GB,
    free: 13.6 * GB,
    used: 6.4 * GB,
    otherPhones: 0,
    images: [
      { role: "device", bytes: 2.8 * GB },
      { role: "server", bytes: 0.14 * GB },
    ],
    parts: [
      { id: "phone", bytes: 22 * 1024 ** 2 },
      { id: "images", bytes: 2.94 * GB },
      { id: "popcan", bytes: 3 * 1024 ** 2 },
      { id: "system", bytes: 3.4 * GB },
    ],
    ...over,
  }
}

test("parts keep the server's order with names, tones and sub-lines", () => {
  const s = diskSegments(breakdown())
  expect(s.map((x) => x.id)).toEqual(["phone", "images", "popcan", "system"])
  expect(s.map((x) => x.tone)).toEqual(["chart-1", "chart-4", "chart-5", "muted"])
  expect(s[0]?.label).toBe("This phone")
  expect(s[1]?.detail).toBe("Phone 2.8 GB · Server 143 MB")
  expect(s[3]?.label).toBe("System and other")
})

test("other phones say how many", () => {
  const s = diskSegments(breakdown({ otherPhones: 2, parts: [{ id: "phones", bytes: GB }] }))
  expect(s[0]?.detail).toBe("2 more phones on this server")
  const one = diskSegments(breakdown({ otherPhones: 1, parts: [{ id: "phones", bytes: GB }] }))
  expect(one[0]?.detail).toBe("1 more phone on this server")
})

test("images without sizes have no sub-line and negative sizes count as zero", () => {
  const s = diskSegments(breakdown({ images: [], parts: [{ id: "images", bytes: -5 }] }))
  expect(s[0]?.detail).toBeUndefined()
  expect(s[0]?.bytes).toBe(0)
})

test("the breakdown hides when the server cannot tell", () => {
  expect(showsBreakdown(undefined)).toBe(false)
  expect(showsBreakdown(breakdown({ available: false }))).toBe(false)
  expect(showsBreakdown(breakdown({ total: 0 }))).toBe(false)
  expect(showsBreakdown(breakdown({ parts: [] }))).toBe(false)
  expect(showsBreakdown(breakdown())).toBe(true)
})

test("the breakdown waits as a skeleton only beside the meter and hides when unavailable", () => {
  expect(diskState(undefined, true, true)).toBe("loading")
  expect(diskState(undefined, true, false)).toBe("hidden")
  expect(diskState(undefined, false, true)).toBe("hidden")
  expect(diskState(breakdown({ available: false }), false, true)).toBe("hidden")
  expect(diskState(breakdown(), true, true)).toBe("shown")
  expect(diskState(breakdown(), false, false)).toBe("shown")
})
