import { expect, test } from "bun:test"
import type { OwnerInfo, Task } from "../api/api.gen"
import {
  columnsOf,
  exportUrl,
  filterOwners,
  isDatabaseName,
  needsApproval,
  ownerName,
  parseUploaded,
  resultColumns,
  toCell,
  toRows,
  uploadUrl,
  toApprove,
} from "./agentdata-model"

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
  {
    owner: { kind: "task", id: "tsk_1" },
    files: [{ name: "parcels.db", size: 10, modTime: 0, schemaVersion: 0 }],
    size: 10,
  },
  {
    owner: { kind: "skill", id: "weather" },
    files: [{ name: "kv.db", size: 5, modTime: 0, schemaVersion: 0 }],
    size: 5,
  },
]

test("owner names and filter", () => {
  const tasks: Task[] = [
    {
      id: "tsk_1",
      name: "Track parcels",
      createdAt: 0,
      updatedAt: 0,
      display: 0,
      enabled: true,
      kind: "agent",
      profile: 0,
    },
  ]
  expect(ownerName(owners[0] as OwnerInfo, tasks)).toBe("Track parcels")
  expect(ownerName(owners[0] as OwnerInfo, undefined)).toBe("tsk_1")
  expect(filterOwners(owners, "PARCEL", tasks).length).toBe(1)
  expect(filterOwners(owners, "kv", tasks).map((o) => o.owner.id)).toEqual(["weather"])
  expect(filterOwners(owners, "  ", tasks).length).toBe(2)
})

test("upload owner, names and urls", () => {
  const up: OwnerInfo = { owner: { kind: "upload", id: "owner" }, files: [], size: 0 }
  expect(ownerName(up, undefined, "Added by you")).toBe("Added by you")
  for (const [name, ok] of [
    ["recipes.sqlite", true],
    ["A.DB", true],
    ["x.db3", true],
    ["notes.txt", false],
    ["db", false],
    ["x.db.exe", false],
  ] as const)
    expect(isDatabaseName(name)).toBe(ok)
  expect(uploadUrl("a b&c=d.db")).toBe("/api/v1/agentdata/upload?name=a+b%26c%3Dd.db")
  expect(uploadUrl("x".repeat(400)).length).toBeLessThan(300)
  expect(exportUrl("skill", "a/b", "f")).toBe("/api/v1/agentdata/skill/a%2Fb/files/f/export")
})

test("upload responses are parsed defensively", () => {
  expect(parseUploaded('{"name":"r","size":4,"modTime":5,"schemaVersion":7}')).toEqual({
    name: "r",
    size: 4,
    modTime: 5,
    schemaVersion: 7,
  })
  expect(parseUploaded('{"name":"r","size":4}')?.modTime).toBe(0)
  expect(parseUploaded("not json")).toBeUndefined()
  expect(parseUploaded("null")).toBeUndefined()
  expect(parseUploaded('{"name":1,"size":4}')).toBeUndefined()
  expect(needsApproval(403)).toBe(true)
  expect(needsApproval(422)).toBe(false)
})

test("only the statement in the editor can be approved", () => {
  expect(toApprove("DELETE FROM a", "DELETE FROM a")).toBe("DELETE FROM a")
  expect(toApprove("DELETE FROM a", "SELECT 1")).toBeUndefined()
  expect(toApprove(undefined, "")).toBeUndefined()
})
