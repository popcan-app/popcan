import { expect, test } from "bun:test"
import { posix } from "node:path"

const root = `${import.meta.dir}/..`
const listed = Bun.spawnSync(["git", "ls-files", "-co", "--exclude-standard"], { cwd: root }).stdout.toString()
const files = listed.split("\n").filter((f) => f && Bun.file(`${root}/${f}`).size > 0)

const paths = new Set(files)
for (const f of files) {
  for (let d = posix.dirname(f); d !== "."; d = posix.dirname(d)) paths.add(d)
}
const top = new Set(files.filter((f) => f.includes("/")).map((f) => f.slice(0, f.indexOf("/"))))
const names = new Set(files.map((f) => posix.basename(f)))
const targets = new Set((await Bun.file(`${root}/Makefile`).text()).match(/^[a-z][a-z0-9-]*(?=:)/gm))
const main = await Bun.file(`${root}/cmd/popcan/main.go`).text()
const commands = new Set([...main.matchAll(/^\tcase (".*"):$/gm)].flatMap((m) => JSON.parse(`[${m[1]}]`) as string[]))

function known(path: string): boolean {
  const clean = path.replace(/\/$/, "").replace(/^\.\//, "")
  if (/[*{]/.test(clean)) {
    const glob = new Bun.Glob(clean)
    return paths.values().some((p) => glob.match(p))
  }
  return paths.has(clean) || paths.has(clean.replace(/\.[A-Z]\w*(\.\w+)*$/, ""))
}

export function wrongNames(readme: string, text: string): string[] {
  const wrong: string[] = []
  const prose = text.replace(/```[\s\S]*?```/g, "").replace(/`[^`\n]*`/g, "code")
  for (const [, link = ""] of prose.matchAll(/\]\(([^)#\s]+)/g)) {
    if (!link.includes(":") && !known(posix.join(posix.dirname(readme), link))) wrong.push(link)
  }
  for (const [, code = ""] of text.matchAll(/`([^`\n]+)`/g)) {
    const make = /^make ([a-z][a-z0-9-]*)/.exec(code)?.[1]
    const command = /^popcan ([a-z][a-z-]*)(?: [-<[].*)?$/.exec(code)?.[1]
    if (make && !targets.has(make)) wrong.push(code)
    if (command && !commands.has(command)) wrong.push(code)
    if (/^[\w.-]+(\/[\w.*{},-]+)+\/?$/.test(code) && top.has(code.split("/")[0] ?? "") && !known(code)) wrong.push(code)
    if (/^[a-z][\w.-]*\.(go|sh|sql)$/.test(code) && !names.has(code)) wrong.push(code)
  }
  return wrong
}

test("every path, make target and command a README names exists", () => {
  const readmes = files.filter((f) => /(^|\/)README\.md$/.test(f) && !f.includes("/vendor/"))
  expect(readmes.length).toBeGreaterThan(150)
  return Promise.all(readmes.map(async (f) => [f, wrongNames(f, await Bun.file(`${root}/${f}`).text())] as const)).then(
    (all) => expect(all.filter(([, wrong]) => wrong.length > 0)).toEqual([]),
  )
})

test("AGENTS.md, ARCHITECTURE.md and UNTRUSTED.md name only what exists", async () => {
  for (const f of ["AGENTS.md", "docs/ARCHITECTURE.md", "docs/UNTRUSTED.md"]) {
    expect([f, wrongNames(f, await Bun.file(`${root}/${f}`).text())]).toEqual([f, []])
  }
})

test("a wrong link, package, file, target or command is found", () => {
  const text =
    "[a](gone.md) [b](main.go) `internal/gone` `internal/store` `gone_file.go` `make gone` `popcan gone` `x](y)`"
  expect(wrongNames("cmd/popcan/README.md", text)).toEqual([
    "gone.md",
    "internal/gone",
    "gone_file.go",
    "make gone",
    "popcan gone",
  ])
})
