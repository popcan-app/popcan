export const allowed = new Set([
  "0BSD",
  "Apache-2.0",
  "Apache-2.0 WITH LLVM-exception",
  "BSD-2-Clause",
  "BSD-3-Clause",
  "BSL-1.0",
  "CC0-1.0",
  "CDLA-Permissive-2.0",
  "ISC",
  "MIT",
  "MIT-0",
  "Unicode-3.0",
  "Unlicense",
  "Zlib",
])

export function permitted(expression: string): boolean {
  const tokens = expression.replaceAll("/", " OR ").match(/[()]|[^\s()]+/g) ?? []
  let at = 0
  const term = (): boolean => {
    const t = tokens[at++]
    if (t === "(") {
      const ok = any()
      return tokens[at++] === ")" && ok
    }
    if (t === undefined || t === ")" || t === "AND" || t === "OR" || t === "WITH") return false
    if (tokens[at] !== "WITH") return allowed.has(t)
    at++
    return allowed.has(`${t} WITH ${tokens[at++]}`)
  }
  const all = (): boolean => {
    let ok = term()
    while (tokens[at] === "AND") {
      at++
      ok = term() && ok
    }
    return ok
  }
  const any = (): boolean => {
    let ok = all()
    while (tokens[at] === "OR") {
      at++
      ok = all() || ok
    }
    return ok
  }
  const ok = any()
  return ok && at === tokens.length
}

export interface Crate {
  name: string
  version: string
  licence: string
}

export function parseTree(out: string): Crate[] {
  const seen = new Map<string, Crate>()
  for (const raw of out.split("\n")) {
    const line = raw.replace(/ \(\*\)$/, "").trim()
    if (line === "") continue
    const [crate = "", licence = ""] = line.split("|")
    const [name = "", version = ""] = crate.split(" ")
    if (name === "popcan-link") continue
    seen.set(`${name} ${version}`, { name, version, licence })
  }
  return [...seen.values()].toSorted((a, b) => {
    const [x, y] = [`${a.name} ${a.version}`, `${b.name} ${b.version}`]
    return x < y ? -1 : x > y ? 1 : 0
  })
}

export const refused = (crates: Crate[]) => crates.filter((c) => !permitted(c.licence))

export const render = (crates: Crate[]) => crates.map((c) => `${c.name} ${c.version} ${c.licence}\n`).join("")
