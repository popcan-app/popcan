import { expect, test } from "bun:test"
import { existsSync, readFileSync } from "node:fs"
import { dirname, join, relative } from "node:path"

const src = join(import.meta.dir, "..")

const FROM = /^(?:import(?! type\b)[^"]*?|export [^"\n]*? from |\} from )"(\.[^"]+)"/gm

function startFiles(): Set<string> {
  const seen = new Set<string>()
  const walk = (file: string) => {
    if (seen.has(file)) return
    seen.add(file)
    for (const [, path = ""] of readFileSync(file, "utf8").matchAll(FROM)) {
      const at = join(dirname(file), path)
      const found = [at, `${at}.ts`, `${at}.tsx`, join(at, "index.ts"), join(at, "index.tsx")].find(
        (f) => /\.tsx?$/.test(f) && existsSync(f),
      )
      if (found) walk(found)
    }
  }
  walk(join(src, "main.tsx"))
  return new Set([...seen].map((f) => relative(src, f)))
}

test("the panel starts with small helpers of the pages only", () => {
  const files = startFiles()
  expect([...files]).toContain("shell/inbox-bell.tsx")
  expect([...files].filter((f) => f.startsWith("pages/")).toSorted()).toEqual([
    "pages/addresses.ts",
    "pages/agreements-model.ts",
    "pages/calls/call-waits-model.ts",
    "pages/calls/calls-model.ts",
    "pages/calls/paths.ts",
    "pages/mcp-sign-in-model.ts",
    "pages/phone-view.ts",
    "pages/settings/agent-mcp-servers-model.ts",
    "pages/settings/map.ts",
    "pages/skills-address.ts",
    "pages/usage-model.ts",
  ])
})
