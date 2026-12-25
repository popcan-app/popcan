import { expect, test } from "bun:test"
import type { DiskBreakdown } from "../api/api.gen"
import { diskRows, showsBreakdown } from "./disk-model"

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
  const s = diskRows(breakdown())
  expect(s.map((x) => x.id)).toEqual(["phone", "images", "rest", "system"])
  expect(s.map((x) => x.tone)).toEqual(["chart-1", "muted", "muted", "muted"])
  expect(s[0]?.label).toBe("The phone")
  expect(s[1]?.detail).toBe("Phone 2.8 GB · Server 143 MB")
  expect(s[3]?.label).toBe("System and other")
})

test("Popcan's own data is told apart and never adds up to more than it is", () => {
  const b = breakdown({ parts: [{ id: "popcan", bytes: 100 }] })
  const usage = [
    { id: "backups", bytes: 50 },
    { id: "skills", bytes: 10 },
    { id: "artifacts", bytes: 5 },
    { id: "traces", bytes: 5 },
    { id: "database", bytes: 20 },
  ]
  expect(diskRows(b, usage).map((x) => [x.id, x.bytes])).toEqual([
    ["backups", 50],
    ["files", 15],
    ["logs", 5],
    ["rest", 30],
  ])
  expect(diskRows(b, [{ id: "backups", bytes: 900 }]).map((x) => [x.id, x.bytes])).toEqual([["backups", 100]])
  expect(diskRows(b, usage)[0]?.href).toBe("/backups")
})

test("other phones say how many", () => {
  const s = diskRows(breakdown({ otherPhones: 2, parts: [{ id: "phones", bytes: GB }] }))
  expect(s[0]?.detail).toBe("2 more phones on this server")
  const one = diskRows(breakdown({ otherPhones: 1, parts: [{ id: "phones", bytes: GB }] }))
  expect(one[0]?.detail).toBe("1 more phone on this server")
})

test("images without sizes have no sub-line and negative sizes count as zero", () => {
  const s = diskRows(breakdown({ images: [], parts: [{ id: "images", bytes: -5 }] }))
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
