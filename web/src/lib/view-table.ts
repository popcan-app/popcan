import type { DataColumn } from "@popcan/ui"
import type { RowFilter, TableColumn } from "../api/api.gen"

export type FilterOp = RowFilter["op"]

const types: Record<TableColumn["kind"], DataColumn["type"]> = {
  text: "text",
  number: "real",
  date: "time",
  time: "time",
  bool: "bool",
}

/** Columns for the kit's grid, headed by their labels. Two with one label stay two columns. */
export function gridColumns(columns: readonly TableColumn[]): DataColumn[] {
  const seen = new Set<string>()
  return columns.map((c) => {
    const name = seen.has(c.label) ? `${c.label} (${c.name})` : c.label
    seen.add(name)
    return { name, type: types[c.kind] }
  })
}

/** What a column can be filtered by, the likeliest first. */
const ops: Record<TableColumn["kind"], FilterOp[]> = {
  text: ["contains", "is", "empty"],
  number: ["from", "to", "empty"],
  date: ["from", "to", "empty"],
  time: ["from", "to", "empty"],
  bool: ["is", "empty"],
}

export const opsFor = (kind: TableColumn["kind"]): readonly FilterOp[] => ops[kind]

const numeric = /^-?\d+(?:[.,]\d+)?$/

/** The filter for what the owner typed, or undefined when it is not a value of the column. */
export function filterOf(column: TableColumn, op: FilterOp, input: string): RowFilter | undefined {
  const text = input.trim()
  if (op === "empty") return { column: column.name, op }
  if (!text) return undefined
  if (column.kind === "bool") return { column: column.name, op, value: text === "yes" }
  if (column.kind === "number")
    return numeric.test(text) ? { column: column.name, op, value: Number(text.replace(",", ".")) } : undefined
  if (column.kind === "text") return { column: column.name, op, value: text.slice(0, 500) }
  const day = /^(\d{4})-(\d{2})-(\d{2})$/.exec(text)
  if (!day) return undefined
  const at = new Date(Number(day[1]), Number(day[2]) - 1, Number(day[3]) + (op === "to" ? 1 : 0))
  const seconds = Math.floor(at.getTime() / 1000)
  return Number.isFinite(seconds) ? { column: column.name, op, value: op === "to" ? seconds - 1 : seconds } : undefined
}
