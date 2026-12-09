import { describe, expect, test } from "bun:test"
import type { BackupItem } from "../api/api.gen"
import { SERVER, attemptsOf, holds, kindOf, labelOf, restoringFor, rowsOf } from "./backups-model"

const at = Date.UTC(2026, 11, 4, 12) / 1000

const b = (over: Partial<BackupItem>): BackupItem => ({
  id: "bk_1",
  trigger: "manual",
  status: "done",
  created: at,
  size: 1,
  parts: ["database"],
  devices: [],
  pinned: false,
  encrypted: false,
  ...over,
})

const items = [
  b({ id: "bk_full", devices: [{ device: "dv_b", name: "Tablet", ref: "s1", size: 0 }] }),
  b({
    id: "bk_one",
    trigger: "before-update",
    device: "dv_a",
    label: "app:com.example.notes",
    devices: [{ device: "dv_a", name: "Phone", ref: "s2", size: 0 }],
  }),
  b({ id: "bk_bad", trigger: "before-update", status: "failed", device: "dv_c", label: "image" }),
]

describe("backups model", () => {
  test("rows are the server, then each device by name", () => {
    const rows = rowsOf(items, "This server")
    expect(rows.map((r) => [r.key, r.name, r.items.map((i) => i.id).join()])).toEqual([
      [SERVER, "This server", "bk_full"],
      ["dv_c", "dv_c", "bk_bad"],
      ["dv_a", "Phone", "bk_one"],
      ["dv_b", "Tablet", "bk_full"],
    ])
    expect(rowsOf(items, "s", 1)).toHaveLength(2)
    expect(rowsOf([], "s")).toHaveLength(1)
  })

  test("a device row holds its own backups and server backups with its snapshot", () => {
    expect(holds(items[0]!, "dv_b")).toBe(true)
    expect(holds(items[0]!, SERVER)).toBe(true)
    expect(holds(items[1]!, SERVER)).toBe(false)
    expect(holds(items[1]!, "dv_b")).toBe(false)
  })

  test("labels and kinds", () => {
    expect(kindOf(items[1]!)).toBe("before-update")
    expect(kindOf(b({ trigger: "schedule" }))).toBe("scheduled")
    expect(labelOf(items[1]!, "dv_a")).toEqual({ key: "app", app: "com.example.notes" })
    expect(labelOf(items[2]!, "dv_c")).toEqual({ key: "image" })
    expect(labelOf(items[0]!, "dv_b")).toEqual({ key: "full" })
    expect(labelOf(items[0]!, SERVER)).toEqual({ key: "server" })
  })

  test("a failed attempt never hides a good one on the same day", () => {
    const days = attemptsOf([b({ status: "failed" }), b({ id: "bk_2" }), b({ id: "bk_3", status: "running" })])
    expect(days).toHaveLength(1)
    expect(days[0]?.status).toBe("ok")
  })

  test("restore progress shows only on the row it belongs to", () => {
    expect(restoringFor({ id: "bk_full", progress: 46 }, SERVER)).toEqual({ id: "bk_full", progress: 46 })
    expect(restoringFor({ id: "bk_full", progress: 46 }, "dv_b")).toBeNull()
    expect(restoringFor({ id: "bk_full", device: "dv_b" }, "dv_b")).toEqual({ id: "bk_full", progress: null })
    expect(restoringFor({ id: "bk_full", device: "dv_b" }, SERVER)).toBeNull()
    expect(restoringFor(undefined, SERVER)).toBeNull()
  })
})
