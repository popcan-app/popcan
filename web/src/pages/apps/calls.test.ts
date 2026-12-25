import { expect, test } from "bun:test"
import { readFileSync } from "node:fs"
import { join } from "node:path"

const ONE_APP =
  /devicesApps(?:Stop|Freeze|ClearData|ClearCache)\(\{([^}]*)\}|devicesAppsLaunch\(\{[^}]*\}, \{([^}]*)\}|devicesPackagesUninstall\(\{([^}]*)\}/g

test("what an app's page does to the app names the profile of the copy", () => {
  const calls = ["about.tsx", "now.tsx"].flatMap((file) =>
    [...readFileSync(join(import.meta.dir, file), "utf8").matchAll(ONE_APP)].map((m) => m[1] ?? m[2] ?? m[3] ?? ""),
  )
  expect(calls.length).toBeGreaterThan(7)
  const everyProfile = calls.filter((args) => !args.includes("user: row.user"))
  expect(everyProfile).toEqual([" package: row.package "])
})
