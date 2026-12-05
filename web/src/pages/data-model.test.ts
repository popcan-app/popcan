import { expect, test } from "bun:test"
import type { AppsDataDeviceData } from "../api/api.gen"
import {
  appsDataHref,
  devicePath,
  downloadPath,
  fileLabels,
  filterStacks,
  groupsOf,
  refineColumns,
  targetOf,
} from "./data-model"

const devices: AppsDataDeviceData[] = [
  {
    id: "dphone",
    name: "Phone",
    kind: "phone",
    online: true,
    source: "live",
    apps: [
      {
        package: "com.example.greenleaf",
        label: "Greenleaf Market",
        copiedAt: 1765263600,
        databases: [
          { path: "data/databases/greenleaf.db", size: 10, wal: true, copied: true, userVersion: 27 },
          { path: "user_de/databases/greenleaf.db", size: 2, wal: false, copied: false, userVersion: 0 },
          { path: "data/databases/offers.db", size: 3, wal: false, copied: true, userVersion: 0 },
        ],
      },
      { package: "org.example.notewise", databases: [] },
    ],
  },
  { id: "dtablet", name: "Tablet", kind: "tablet", online: false, source: "copy", apps: [] },
]

test("groups carry status and the newest copy", () => {
  const g = groupsOf(devices)
  expect(g.map((x) => x.status)).toEqual(["ok", "off"])
  expect(g[0]?.copiedAt).toBe(1765263600)
  expect(g[1]?.copiedAt).toBe(0)
  expect(g[0]?.stacks.map((s) => s.key)).toEqual(["dphone/com.example.greenleaf", "dphone/org.example.notewise"])
})

test("filter matches names, packages and database paths", () => {
  const stacks = groupsOf(devices)[0]?.stacks ?? []
  expect(filterStacks(stacks, "GREEN").length).toBe(1)
  expect(filterStacks(stacks, "notewise").length).toBe(1)
  expect(filterStacks(stacks, "offers").length).toBe(1)
  expect(filterStacks(stacks, "  ").length).toBe(2)
  expect(filterStacks(stacks, "zzz").length).toBe(0)
})

test("query parameters preselect only valid ids", () => {
  expect(targetOf("/apps-data?device=dphone&package=com.example.notes")).toBe("dphone/com.example.notes")
  expect(targetOf("/apps-data")).toBeUndefined()
  expect(targetOf("/apps-data?device=../x&package=com.example.notes")).toBeUndefined()
  expect(targetOf("/apps-data?device=dphone&package=<script>")).toBeUndefined()
  expect(targetOf(appsDataHref("dphone", "com.example.notes"))).toBe("dphone/com.example.notes")
})

test("file labels disambiguate equal names", () => {
  const labels = fileLabels(devices[0]?.apps[0]?.databases ?? [])
  expect(labels.get("data/databases/offers.db")).toBe("offers.db")
  expect(labels.get("data/databases/greenleaf.db")).toBe("data/databases/greenleaf.db")
  expect(labels.get("user_de/databases/greenleaf.db")).toBe("user_de/databases/greenleaf.db")
})

test("paths", () => {
  expect(devicePath("com.example.a", "data/databases/a.db")).toBe("/data/data/com.example.a/databases/a.db")
  expect(devicePath("com.example.a", "user_de/databases/a.db")).toBe("/data/user_de/0/com.example.a/databases/a.db")
  expect(downloadPath("dphone", "com.example.a", "data/databases/a b.db")).toBe(
    "/api/v1/apps-data/dphone/com.example.a/download?db=data%2Fdatabases%2Fa+b.db",
  )
})

test("columns become json or millisecond times from the values", () => {
  const cols = refineColumns(
    [
      { name: "meta", type: "text" },
      { name: "title", type: "text" },
      { name: "updated_at", type: "time" },
      { name: "created_at", type: "time" },
      { name: "empty", type: "text" },
    ],
    [
      ['{"tier":"gold"}', "{not json", 1765263600000, 1765263600, null],
      ["[1,2]", "Milk", null, null, null],
      [null, "x", 1765263600001, 1, null],
    ],
  )
  expect(cols.map((c) => c.type)).toEqual(["json", "text", "time", "time", "text"])
  expect(cols[2]?.timeUnit).toBe("ms")
  expect(cols[3]?.timeUnit).toBeUndefined()
  expect(refineColumns([{ name: "n", type: "text" }], [["1"], ['"s"']])[0]?.type).toBe("text")
})
