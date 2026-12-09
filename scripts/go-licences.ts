import { readdirSync } from "node:fs"
import { fileURLToPath } from "node:url"
import { classify, permitted, primaryLicence } from "./licences"

const root = fileURLToPath(new URL("../", import.meta.url))
const path = `${root}cmd/popcan/THIRD-PARTY`

const overrides: Record<string, string> = {
  "github.com/modelcontextprotocol/go-sdk": "Apache-2.0 AND MIT",
}

const weakCopyleft = new Set(["MPL-2.0"])

const modules = new Map<string, { path: string; version: string; dir: string }>()
for (const arch of ["amd64", "arm64"]) {
  const list = Bun.spawnSync(
    [
      "go",
      "list",
      "-deps",
      "-f",
      "{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}",
      "./cmd/popcan",
    ],
    { cwd: root, env: { ...process.env, GOOS: "linux", GOARCH: arch, CGO_ENABLED: "0" }, stderr: "inherit" },
  )
  if (!list.success) process.exit(1)
  for (const line of list.stdout.toString().split("\n")) {
    const [p = "", version = "", dir = ""] = line.split(" ")
    if (p !== "") modules.set(`${p} ${version}`, { path: p, version, dir })
  }
}

let failed = modules.size === 0
const lines: string[] = []
for (const key of [...modules.keys()].toSorted()) {
  const m = modules.get(key)
  if (!m) continue
  const file = readdirSync(m.dir).find((f) => primaryLicence.test(f))
  const licence = overrides[m.path] ?? (file ? classify(await Bun.file(`${m.dir}/${file}`).text()) : "")
  if (!permitted(licence, weakCopyleft)) {
    console.error(`refused licence: ${key}: ${licence || "none"}`)
    failed = true
  }
  lines.push(`${key} ${licence}\n`)
}
if (failed) process.exit(1)
const text = lines.join("")
if (process.argv[2] === "write") {
  await Bun.write(path, text)
} else if ((await Bun.file(path).text()) !== text) {
  console.error("cmd/popcan/THIRD-PARTY is stale; run make go-licences")
  process.exit(1)
}
