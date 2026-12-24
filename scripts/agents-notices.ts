import { readdirSync } from "node:fs"
import { join } from "node:path"
import { permitted } from "./licences"

const root = process.argv[2]
if (!root) throw new Error("usage: agents-notices.ts <agents checkout with node_modules>")

type Manifest = { name: string; version: string; license?: string; dependencies?: Record<string, string> }

const manifest = async (dir: string): Promise<Manifest> =>
  (await Bun.file(join(dir, "package.json")).json()) as Manifest

const found = new Map<string, string>()
const queue = ["packages/runner", "packages/supervisor"].map((p) => join(root, p))
for (const dir of queue) {
  for (const name of Object.keys((await manifest(dir)).dependencies ?? {})) {
    if (name.startsWith("@popcan/") || found.has(name)) continue
    const at = join(root, "node_modules", name)
    found.set(name, at)
    queue.push(at)
  }
}

const parts = [
  "runner.js, supervisor.js and bundler.js are built from popcan-app/agents, which is under the Apache License 2.0\n" +
    "(LICENSES/Apache-2.0.txt). runner.js and bundler.js contain the packages below under their own licences.\n",
]
for (const [name, dir] of [...found].toSorted(([a], [b]) => (a < b ? -1 : 1))) {
  const m = await manifest(dir)
  if (!m.license || !permitted(m.license)) throw new Error(`${name}: licence ${m.license ?? "unknown"} is not allowed`)
  const file = readdirSync(dir).find((f) => /^licen[cs]e/i.test(f))
  if (!file) throw new Error(`${name}: no licence text`)
  const text = (await Bun.file(join(dir, file)).text()).trim()
  parts.push(`${"-".repeat(80)}\n${name} ${m.version} (${m.license})\n\n${text}\n`)
}
await Bun.write(Bun.stdout, parts.join("\n"))
