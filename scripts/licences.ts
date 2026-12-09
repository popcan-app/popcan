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
  "OFL-1.1",
  "Unicode-3.0",
  "Unlicense",
  "Zlib",
])

export function permitted(expression: string, extra: ReadonlySet<string> = new Set()): boolean {
  const known = (id: string) => allowed.has(id) || extra.has(id)
  const tokens = expression.replaceAll("/", " OR ").match(/[()]|[^\s()]+/g) ?? []
  let at = 0
  const term = (): boolean => {
    const t = tokens[at++]
    if (t === "(") {
      const ok = any()
      return tokens[at++] === ")" && ok
    }
    if (t === undefined || t === ")" || t === "AND" || t === "OR" || t === "WITH") return false
    if (tokens[at] !== "WITH") return known(t)
    at++
    return known(`${t} WITH ${tokens[at++]}`)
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
  const result = any()
  return result && at === tokens.length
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

const markers: [RegExp, string][] = [
  [/MIT No Attribution/i, "MIT-0"],
  [/Mozilla Public License,? (version )?2\.0/i, "MPL-2.0"],
  [/Apache License,?\s+Version 2\.0/i, "Apache-2.0"],
  [/SIL OPEN FONT LICENSE Version 1\.1/i, "OFL-1.1"],
  [/Permission is hereby granted, free of charge/i, "MIT"],
  [/Permission to use, copy, modify, and(\/or)? distribute this software for any/i, "ISC"],
  [
    /Redistribution and use in source and binary forms[\s\S]*(Neither the name|names of its\s+contributors)/i,
    "BSD-3-Clause",
  ],
  [/Redistribution and use in source and binary forms/i, "BSD-2-Clause"],
]

export function classify(text: string): string {
  const spdx = text.match(/SPDX-License-Identifier:\s*([^`\n]+)/)
  if (spdx?.[1]) return spdx[1].trim()
  const found = new Set(markers.filter(([re]) => re.test(text)).map(([, id]) => id))
  if (found.has("BSD-3-Clause")) found.delete("BSD-2-Clause")
  if (found.has("MIT-0")) found.delete("MIT")
  return [...found].toSorted().join(" AND ")
}

export const primaryLicence = /^(licen[cs]e|copying|unlicense)(\.(md|txt))?$/i
export const licenceFile = /^(licen[cs]e|copying|notice|unlicense|patents)/i
