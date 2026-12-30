import type { CodeCompletion, CodeCompletions, CodeHelp, CodePlace } from "@popcan/ui"
import { t, type MessageKey } from "../../i18n"
import { COMPOSE_FIELDS, type ComposeField } from "./fields.gen"
import { lineText } from "./model"
import { nameAt, namesBelow, placeAt } from "./outline"

const byPath = new Map(COMPOSE_FIELDS.map((f) => [f.path, f]))
const known = new Set<string>()
const below = new Map<string, { name: string; field: ComposeField }[]>()
for (const field of COMPOSE_FIELDS) {
  const parts = field.path.split(".")
  let path = ""
  for (const part of parts) {
    path = path ? `${path}.${part}` : part
    known.add(path)
    if (path.endsWith("[]")) known.add(path.slice(0, -2))
  }
  const name = parts.at(-1) ?? ""
  const parent = parts.slice(0, -1).join(".")
  if (name !== "*" && !name.endsWith("[]")) below.set(parent, [...(below.get(parent) ?? []), { name, field }])
}

/** The path as the list of fields writes it, or nothing for one it does not know. */
export function patternOf(path: readonly string[]): string | undefined {
  let out = ""
  for (const name of path) {
    if (name === "[]" && byPath.get(out)?.form === "list") {
      out += "[]"
      continue
    }
    const next = [out ? `${out}.${name}` : name, out ? `${out}.*` : "*"]
    const found = next.find((p) => known.has(p))
    if (found === undefined) return undefined
    out = found
  }
  return out
}

export function fieldOf(path: readonly string[]): ComposeField | undefined {
  const pattern = patternOf(path)
  return pattern === undefined ? undefined : byPath.get(pattern)
}

const USES: Readonly<Record<"dropped" | "refused", MessageKey>> = {
  dropped: "serverapps.editor.dropped",
  refused: "serverapps.editor.refused",
}

/** What a field is for, or why Popcan does not use it. */
export function fieldText(field: ComposeField): string {
  if (field.use === "used") return field.text ? t(field.text) : ""
  const name = field.path.split(".").at(-1) ?? ""
  const why =
    field.code && field.code !== "later"
      ? lineText({
          answer: field.use,
          code: field.code,
          column: 0,
          detail: name,
          file: "",
          line: 0,
          path: field.path,
          service: "",
        })
      : ""
  return why ? `${t(USES[field.use])} ${why}` : t(USES[field.use])
}

export interface Told {
  name: string
  text: string
  example: string
  from: number
  to: number
}

/** What the line of a place is about. */
export function toldAt({ text, offset }: CodePlace): Told | undefined {
  const at = nameAt(text, offset)
  if (!at) return undefined
  let path = at.path
  let field = fieldOf(path)
  while (!field && path.at(-1) === "[]") {
    path = path.slice(0, -1)
    field = fieldOf(path)
  }
  if (!field) return undefined
  const says = fieldText(field)
  if (!says) return undefined
  const name = path.findLast((p) => p !== "[]") ?? ""
  return { name, text: says, example: field.example, from: at.from, to: at.to }
}

export function helpAt(place: CodePlace): CodeHelp | undefined {
  const told = toldAt(place)
  if (!told || place.offset < told.from || place.offset > told.to) return undefined
  return { from: told.from, to: told.to, title: told.name, text: told.text }
}

const SERVICE_FIELDS = new Set([
  "x-popcan.web.service",
  "x-popcan.connect[].from",
  "x-popcan.copies.databases[].service",
  "x-popcan.copies.stop[]",
  "services.*.depends_on[]",
])

const FILE_ITEMS = new Set(["x-popcan.fill[]", "x-popcan.start[].from"])

const plain = (names: readonly string[], kind: "value" | "file"): CodeCompletion[] =>
  names.map((label) => ({ label, kind }))

function valuesFor(path: string, text: string, files: readonly string[]): CodeCompletion[] {
  if (SERVICE_FIELDS.has(path)) return plain(namesBelow(text, ["services"]), "value")
  const own = files.map((f) => `./files/${f}`)
  if (FILE_ITEMS.has(path)) return plain(own, "file")
  if (path === "services.*.volumes[]")
    return [
      ...own.map((label): CodeCompletion => ({ label, apply: `${label}:/`, kind: "file" })),
      { label: "./data", apply: "./data:/", kind: "value", info: t("serverapps.editor.ownFolder") },
    ]
  const field = byPath.get(path)
  if (field?.form === "flag") return plain(["true", "false"], "value")
  return plain(field?.values ?? [], "value")
}

function written(name: string, field: ComposeField, column: number): Pick<CodeCompletion, "apply" | "more"> {
  const inner = " ".repeat(column + 2)
  if (field.form === "map") return { apply: `${name}:\n${inner}`, more: true }
  if (field.form === "list") return { apply: `${name}:\n${inner}- `, more: true }
  return {
    apply: `${name}: `,
    more: field.form === "flag" || field.form === "one-of" || SERVICE_FIELDS.has(field.path),
  }
}

/** What could stand at a place of a compose file: names that are not there yet, values, and the files beside it. */
export function completeAt({ text, offset }: CodePlace, files: readonly string[]): CodeCompletions | undefined {
  const at = placeAt(text, offset)
  if (!at) return undefined
  const above = patternOf(at.above)
  if (above === undefined) return undefined
  if (at.part === "value") {
    const path = at.key === undefined ? undefined : patternOf([...at.above, at.key])
    const options = path === undefined ? [] : valuesFor(path, text, files)
    return options.length > 0 ? { from: at.from, options } : undefined
  }
  const there = at.above.includes("[]") ? [] : namesBelow(text, at.above)
  const options: CodeCompletion[] = (below.get(above) ?? [])
    .filter(({ name, field }) => field.use === "used" && (name === at.key || !there.includes(name)))
    .map(({ name, field }) => {
      const { apply, more } = at.key === undefined ? written(name, field, at.column) : { apply: name, more: false }
      return { label: name, info: `${fieldText(field)}\n${field.example}`, apply, more }
    })
  if (at.item) options.unshift(...valuesFor(above, text, files))
  return options.length > 0 ? { from: at.from, options } : undefined
}
