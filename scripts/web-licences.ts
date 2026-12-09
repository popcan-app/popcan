import { readdirSync } from "node:fs"
import { dirname, join } from "node:path"
import { fileURLToPath } from "node:url"
import { licenceFile, permitted } from "./licences"

const root = fileURLToPath(new URL("../", import.meta.url))
const web = join(root, "web")
const report = join(root, "internal/webui/static/.vite/licenses.md")
const path = join(web, "THIRD-PARTY")

const cssFiles = (dir: string): string[] =>
  readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    if (e.name === "node_modules") return []
    const p = join(dir, e.name)
    return e.isDirectory() ? cssFiles(p) : e.name.endsWith(".css") ? [p] : []
  })

interface Pkg {
  name: string
  version: string
  licence: string
  dir?: string
}

const pkgs = new Map<string, Pkg>()
const text = await Bun.file(report).text()
for (const m of text.matchAll(/^## (\S+) - (\S+) \((.*)\)$/gm)) {
  const [, name = "", version = "", licence = ""] = m
  pkgs.set(`${name} ${version}`, { name, version, licence })
}
if (pkgs.size === 0) {
  console.error(`${report} lists no packages; run make web first`)
  process.exit(1)
}

const css = new Map<string, Pkg>()
for (const file of [...cssFiles(join(web, "src")), ...cssFiles(join(web, "vendor"))]) {
  for (const m of (await Bun.file(file).text()).matchAll(/@import\s+"([^".][^"]*)"/g)) {
    const spec = m[1] ?? ""
    const parts = spec.split("/")
    const name = spec.startsWith("@") ? parts.slice(0, 2).join("/") : (parts[0] ?? "")
    if (name.startsWith("@popcan/")) continue
    const manifest = Bun.resolveSync(`${name}/package.json`, dirname(file))
    const json = await Bun.file(manifest).json()
    const p = { name, version: json.version, licence: json.license ?? "", dir: dirname(manifest) }
    css.set(`${name} ${p.version}`, p)
    pkgs.set(`${name} ${p.version}`, p)
  }
}

const sorted = [...pkgs.keys()].toSorted().map((k) => pkgs.get(k) as Pkg)
const bad = sorted.filter((p) => !permitted(p.licence))
for (const p of bad) console.error(`refused licence: ${p.name} ${p.version}: ${p.licence || "none"}`)
if (bad.length > 0) process.exit(1)
const list = sorted.map((p) => `${p.name} ${p.version} ${p.licence}\n`).join("")

const mode = process.argv[2]
if (mode === "write") {
  await Bun.write(path, list)
} else if (mode === "bundle") {
  let extra = ""
  for (const p of css.values()) {
    const files = readdirSync(p.dir as string).filter((f) => licenceFile.test(f))
    if (files.length === 0) {
      console.error(`no licence file: ${p.name} ${p.version}`)
      process.exit(1)
    }
    extra += `\n## ${p.name} - ${p.version} (${p.licence})\n\n`
    for (const f of files) extra += `${(await Bun.file(join(p.dir as string, f)).text()).trim()}\n`
  }
  await Bun.write(report, `${text.trimEnd()}\n${extra}`)
} else if ((await Bun.file(path).text()) !== list) {
  console.error("web/THIRD-PARTY is stale; run make web-licences")
  process.exit(1)
}
