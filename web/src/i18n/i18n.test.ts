import { expect, test } from "bun:test"
import { has, keys, t, tOr } from "./index"

test("strings come from the vendored translations", () => {
  expect(keys().length).toBeGreaterThan(100)
  expect(has("shell.section.devices")).toBe(true)
  expect(t("shell.section.devices")).toBe("Devices")
  expect(t("shell.count.devices", { count: 1 })).toBe("1 device")
  expect(t("shell.count.devices", { count: 3 })).toBe("3 devices")
})

test("a missing key renders the key, never throws", () => {
  expect(tOr("nope.missing", "fallback")).toBe("fallback")
  expect(has("nope.missing")).toBe(false)
})

test("every literal key the panel asks for exists", async () => {
  const missing: string[] = []
  let files = 0
  const root = `${import.meta.dir}/..`
  for (const f of new Bun.Glob("**/*.tsx").scanSync(root)) {
    files++
    const s = await Bun.file(`${root}/${f}`).text()
    for (const m of s.matchAll(/\bt\(\s*"([\w.]+)"/g)) if (!has(m[1]!)) missing.push(`${f}: ${m[1]}`)
  }
  expect(files).toBeGreaterThan(20)
  expect(missing).toEqual([])
})

test("tags stay text for the caller to split", () => {
  expect(t("apps.storage.databasesNote")).toContain("<link>Apps data</link>")
})
