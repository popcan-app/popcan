import { t } from "../i18n"

export interface ValueRow {
  id: number
  name: string
  text: string
  /** What the server has, and how it was written here */
  was?: { text: string; value: unknown }
}

const MAX = 8000

function read(text: string): unknown {
  try {
    const value: unknown = JSON.parse(text)
    return typeof value === "number" && Math.abs(value) > Number.MAX_SAFE_INTEGER ? text : value
  } catch {
    return text
  }
}

/** A text that would be read as something else stands in straight quotes. */
export function writeValue(value: unknown): string {
  if (typeof value !== "string") return JSON.stringify(value) ?? ""
  return read(value) === value && !/[\r\n]/.test(value) ? value : JSON.stringify(value)
}

export function valueRows(params: unknown): ValueRow[] {
  if (typeof params !== "object" || params === null || Array.isArray(params)) return []
  return Object.entries(params).map(([name, value], id) => {
    const text = writeValue(value)
    return { id, name, text, was: { text, value } }
  })
}

export type Values = { ok: true; value: Record<string, unknown> | undefined } | { ok: false; error: string }

export function valuesOf(rows: readonly ValueRow[]): Values {
  const out = new Map<string, unknown>()
  for (const row of rows) {
    const name = row.name.trim()
    if (!name && !row.text.trim()) continue
    if (!name) return { ok: false, error: t("tasks.values.unnamed") }
    if (out.has(name)) return { ok: false, error: t("tasks.values.twice", { name }) }
    out.set(name, row.was?.text === row.text ? row.was.value : read(row.text))
  }
  if (out.size === 0) return { ok: true, value: undefined }
  const value = Object.fromEntries(out)
  return JSON.stringify(value).length > MAX ? { ok: false, error: t("tasks.values.tooLong") } : { ok: true, value }
}

export function valuesText(params: unknown): string {
  const rows = valueRows(params)
  if (rows.length > 0) return rows.map((r) => `${r.name} ${r.text}`).join(", ")
  const bare = typeof params !== "object" || Array.isArray(params)
  return params !== undefined && bare ? JSON.stringify(params) : t("tasks.values.none")
}
