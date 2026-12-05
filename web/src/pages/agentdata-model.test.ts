import { expect, test } from "bun:test"
import type { OwnerInfo, Task } from "../api/api.gen"
import { columnsOf, filterOwners, ownerName, resultColumns, toCell, toRows } from "./agentdata-model"

test("cells decode blobs and never pass objects through", () => {
  expect(toCell(null)).toBeNull()
  expect(toCell(3)).toBe(3)
  expect(toCell("<script>")).toBe("<script>")
  expect(toCell({ $blob: 12 })).toEqual({ type: "blob", size: 12 })
  expect(toCell({ $blob: -1 })).toBe('{"$blob":-1}')
  expect(toCell({ $blob: "x" })).toBe('{"$blob":"x"}')
  expect(toCell([1, 2])).toBe("[1,2]")
  expect(toCell({ $blob: 3, $mime: "image/png", $head: "iVBO" })).toEqual({
    type: "blob",
    size: 3,
    mime: "image/png",
    bytes: new Uint8Array([0x89, 0x50, 0x4e]),
  })
  expect(toCell({ $blob: 3, $mime: "<b>", $head: "%%%" })).toEqual({ type: "blob", size: 3 })
  expect(toRows([[1, null, { $blob: 0 }]])).toEqual([[1, null, { type: "blob", size: 0 }]])
})

test("columns map declared types and time names", () => {
  const c = columnsOf([
    { name: "id", type: "INTEGER", pk: true, notNull: true },
    { name: "updated_at", type: "INTEGER", pk: false, notNull: false },
    { name: "body", type: "", pk: false, notNull: false },
  ])
  expect(c.map((x) => x.type).slice(0, 2)).toEqual(["integer", "time"])
  expect(c[0]?.primaryKey).toBe(true)
})

test("result columns infer from the first non-null value", () => {
  const cols = resultColumns(
    ["a", "b", "c", "d"],
    [
      [null, 1.5, "x", { type: "blob", size: 1 }],
      [2, 1, "y", null],
    ],
  )
  expect(cols.map((c) => c.type)).toEqual(["integer", "real", "text", "blob"])
  expect(resultColumns(["a"], [])).toEqual([{ name: "a", type: "text" }])
})

const owners: OwnerInfo[] = [
  { owner: { kind: "task", id: "tsk_1" }, files: [{ name: "parcels.db", size: 10 }], size: 10 },
  { owner: { kind: "skill", id: "weather" }, files: [{ name: "kv.db", size: 5 }], size: 5 },
]

test("owner names and filter", () => {
  const tasks: Task[] = [
    { id: "tsk_1", name: "Track parcels", createdAt: 0, updatedAt: 0, display: 0, enabled: true, kind: "agent" },
  ]
  expect(ownerName(owners[0] as OwnerInfo, tasks)).toBe("Track parcels")
  expect(ownerName(owners[0] as OwnerInfo, undefined)).toBe("tsk_1")
  expect(filterOwners(owners, "PARCEL", tasks).length).toBe(1)
  expect(filterOwners(owners, "kv", tasks).map((o) => o.owner.id)).toEqual(["weather"])
  expect(filterOwners(owners, "  ", tasks).length).toBe(2)
})
