import { expect, test } from "bun:test"
import { join } from "node:path"

const css = await Bun.file(join(import.meta.dir, "app.css")).text()
const kit = join(import.meta.dir, "../vendor/label/ui/src")

test("the rules for narrow screens name only parts the kit has", async () => {
  const narrow = css.slice(css.indexOf("@media (width < 48rem)"))
  const slots = new Set([...narrow.matchAll(/data-slot="([a-z-]+)"/g)].map((m) => m[1]))
  expect(slots.size).toBeGreaterThan(20)
  const sources = await Promise.all(
    [...new Bun.Glob("**/*.tsx").scanSync(kit)].map((file) => Bun.file(join(kit, file)).text()),
  )
  const all = sources.join("\n")
  expect([...slots].filter((slot) => !all.includes(`"${slot}"`))).toEqual([])
})

test("a field on a narrow screen has text the browser does not zoom into", () => {
  expect(css).toMatch(/textarea:not\(\[data-slot="code-view"\] \*\) \{\s*font-size: 1rem;/)
})
