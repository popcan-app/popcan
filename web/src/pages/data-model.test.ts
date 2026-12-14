import { expect, test } from "bun:test"
import type { AppsDataPhoneData } from "../api/api.gen"
import {
  appsDataHref,
  devicePath,
  downloadUrl,
  fileLabels,
  filterStacks,
  phoneStatus,
  refineColumns,
  stacksOf,
  targetOf,
  userOf,
} from "./data-model"

const phone: AppsDataPhoneData = {
  online: true,
  user: 0,
  profiles: [
    { name: "Owner", running: true, type: "full", user: 0 },
    { name: "Work", running: true, type: "clone", user: 10 },
  ],
  apps: [
    {
      package: "com.example.greenleaf",
      label: "Greenleaf Market",
      databases: [
        { path: "data/databases/greenleaf.db", size: 10, wal: true, mtime: 1765263600 },
        { path: "user_de/databases/greenleaf.db", size: 2, wal: false, mtime: 1765263500 },
        { path: "data/databases/offers.db", size: 3, wal: false, mtime: 1765263400 },
      ],
    },
    { package: "org.example.notewise", databases: [] },
  ],
}

test("phone status and stacks map live data and profile user", () => {
  expect(phoneStatus(phone)).toBe("ok")
  expect(phoneStatus({ online: false, apps: [] })).toBe("off")
  expect(phoneStatus(undefined)).toBe("off")
  expect(stacksOf(phone).map((s) => s.key)).toEqual(["com.example.greenleaf", "org.example.notewise"])
  expect(
    stacksOf({ online: true, user: 10, apps: [{ package: "com.example.a", databases: [] }] }).map((s) => s.key),
  ).toEqual(["com.example.a@10"])
})

test("filter matches names, packages and database paths", () => {
  const stacks = stacksOf(phone)
  expect(filterStacks(stacks, "GREEN").length).toBe(1)
  expect(filterStacks(stacks, "notewise").length).toBe(1)
  expect(filterStacks(stacks, "offers").length).toBe(1)
  expect(filterStacks(stacks, "  ").length).toBe(2)
  expect(filterStacks(stacks, "zzz").length).toBe(0)
})

test("query parameters preselect only valid packages and profiles", () => {
  expect(targetOf("/apps-data?package=com.example.notes")).toBe("com.example.notes")
  expect(targetOf("/apps-data?package=com.example.notes&user=10")).toBe("com.example.notes@10")
  expect(targetOf("/apps-data")).toBeUndefined()
  expect(targetOf("/apps-data?package=<script>")).toBeUndefined()
  expect(targetOf(appsDataHref("com.example.notes"))).toBe("com.example.notes")
  expect(targetOf(appsDataHref("com.example.notes", 10))).toBe("com.example.notes@10")
  expect(userOf("/apps-data?user=12")).toBe(12)
  expect(userOf("/apps-data?user=1000")).toBe(0)
  expect(userOf("/apps-data?user=-1")).toBe(0)
})

test("file labels disambiguate equal names", () => {
  const labels = fileLabels(phone.apps[0]?.databases ?? [])
  expect(labels.get("data/databases/offers.db")).toBe("offers.db")
  expect(labels.get("data/databases/greenleaf.db")).toBe("data/databases/greenleaf.db")
  expect(labels.get("user_de/databases/greenleaf.db")).toBe("user_de/databases/greenleaf.db")
})

test("paths", () => {
  expect(devicePath("com.example.a", "data/databases/a.db")).toBe("/data/data/com.example.a/databases/a.db")
  expect(devicePath("com.example.a", "data/databases/a.db", 10)).toBe("/data/user/10/com.example.a/databases/a.db")
  expect(devicePath("com.example.a", "user_de/databases/a.db")).toBe("/data/user_de/0/com.example.a/databases/a.db")
  expect(devicePath("com.example.a", "user_de/databases/a.db", 10)).toBe(
    "/data/user_de/10/com.example.a/databases/a.db",
  )
  expect(downloadUrl("com.example.a", "data/databases/a b.db")).toBe(
    "/api/v1/apps-data/com.example.a/download?db=data%2Fdatabases%2Fa+b.db",
  )
  expect(downloadUrl("com.example.a", "data/databases/a.db", 10)).toBe(
    "/api/v1/apps-data/com.example.a/download?db=data%2Fdatabases%2Fa.db&user=10",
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
