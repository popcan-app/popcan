import { expect, test } from "bun:test"
import { addMessages, has, keys, t, tOr } from "./index"

test("strings come from the vendored translations", () => {
  expect(keys().length).toBeGreaterThan(100)
  expect(has("shell.section.phone")).toBe(true)
  expect(t("shell.section.phone")).toBe("Phone")
  expect(t("shell.count.wallet", { count: 1 })).toBe("1 needs action")
  expect(t("shell.count.wallet", { count: 3 })).toBe("3 need action")
})

test("a missing key renders the key, never throws", () => {
  expect(tOr("nope.missing", "fallback")).toBe("fallback")
  expect(has("nope.missing")).toBe(false)
})

test("words that come later join those of the start", () => {
  addMessages({ "nope.later": "Later" })
  expect(tOr("nope.later", "fallback")).toBe("Later")
  expect(t("shell.section.phone")).toBe("Phone")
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
