import type { ViewConfigField } from "../api/api.gen"

export type Draft = string | boolean

/** A setting as it stands in its input. A list has one entry on each line. */
export function draftOf(f: ViewConfigField): Draft {
  if (f.kind === "switch") return f.value === true
  if (f.kind === "list") return Array.isArray(f.value) ? f.value.join("\n") : ""
  return typeof f.value === "string" || typeof f.value === "number" ? String(f.value) : ""
}

const numeric = /^-?\d+(?:[.,]\d+)?$/

/** What to store for an input, or undefined when it is not a value of the setting. null takes the default back. */
export function settingOf(f: ViewConfigField, draft: Draft): unknown {
  if (f.kind === "switch") return draft === true
  const text = String(draft)
  if (f.kind === "list")
    return text
      .split("\n")
      .map((line) => line.trim())
      .filter((line) => line !== "")
  if (f.kind !== "number") return text
  const n = text.trim()
  if (n === "") return null
  return numeric.test(n) ? Number(n.replace(",", ".")) : undefined
}

/** The settings that were changed, with the names of those that cannot be stored. */
export function changedSettings(fields: readonly ViewConfigField[], drafts: Readonly<Record<string, Draft>>) {
  const values: Record<string, unknown> = {}
  const bad: string[] = []
  for (const f of fields) {
    const draft = Object.hasOwn(drafts, f.name) ? drafts[f.name] : undefined
    if (draft === undefined || draft === draftOf(f) || f.kind === "other") continue
    const value = settingOf(f, draft)
    if (value === undefined) bad.push(f.name)
    else values[f.name] = value
  }
  return { values, bad }
}
