import { expect, test } from "bun:test"
import { entries, matches, otherDevices, runningPackages } from "./apps"

const pkgs = [
  {
    package: "com.example.notes",
    versionName: "1.2",
    versionCode: 12,
    system: false,
    enabled: true,
    firstInstall: 0,
    lastUpdate: 0,
  },
  { package: "android.ext", versionCode: 3, system: true, enabled: false, firstInstall: 0, lastUpdate: 0 },
  { package: "com.example.zeta", versionCode: 1, system: false, enabled: true, firstInstall: 0, lastUpdate: 0 },
]
const apps = [
  { package: "com.example.notes", label: "Notes", system: false },
  { package: "com.example.zeta", label: "\u202eZeta", system: false },
]

test("entries merge launcher labels into packages and sort by name", () => {
  const list = entries("d1", pkgs, apps)
  expect(list.map((e) => e.pkg)).toEqual(["android.ext", "com.example.notes", "com.example.zeta"])
  expect(list[0]).toMatchObject({ id: "d1:android.ext", name: "android.ext", version: "3", launchable: false })
  expect(list[1]).toMatchObject({ name: "Notes", version: "1.2", launchable: true })
})

test("matches filters by kind and query", () => {
  const [sys, notes] = entries("d1", pkgs, apps)
  expect(matches(notes!, "user", "")).toBe(true)
  expect(matches(sys!, "user", "")).toBe(false)
  expect(matches(sys!, "sys", "EXT")).toBe(true)
  expect(matches(notes!, "all", "nope")).toBe(false)
  expect(matches(notes!, "all", " notes ")).toBe(true)
})

test("running comes from the launcher list or the process list, and filters", () => {
  const list = entries(
    "d1",
    pkgs,
    [{ ...apps[0]!, running: true }, apps[1]!],
    runningPackages([{ packages: ["android.ext"] }, { packages: null }]),
  )
  expect(list.filter((e) => matches(e, "run", "")).map((e) => e.pkg)).toEqual(["android.ext", "com.example.notes"])
  expect(list.find((e) => e.pkg === "com.example.zeta")?.running).toBe(false)
})

test("other devices list installed ones first and never the current one", () => {
  const [, notes] = entries("d1", pkgs, apps)
  const loaded = { d1: entries("d1", pkgs, apps), d3: entries("d3", pkgs.slice(0, 1), apps) }
  const out = otherDevices([{ id: "d1" }, { id: "d2" }, { id: "d3" }], notes!, loaded)
  expect(out.map((o) => [o.device.id, o.installed])).toEqual([
    ["d3", true],
    ["d2", false],
  ])
})
