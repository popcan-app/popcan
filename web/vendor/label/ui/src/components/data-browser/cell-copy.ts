import { capText, cellLimits, isBlob, viewCell, type CellValue, type DataColumn, type TimeFormatter } from "./cells"

export type CopyValues = "readable" | "stored"

function numberText(value: number): string {
  if (Number.isNaN(value)) return "NaN"
  if (!Number.isFinite(value)) return value > 0 ? "Infinity" : "-Infinity"
  return String(value)
}

export function cellCopyText(
  value: CellValue | undefined,
  column: Pick<DataColumn, "type" | "timeUnit">,
  formatTime: TimeFormatter,
  values: CopyValues = "readable",
): string | null {
  if (value === null || value === undefined) return ""
  if (isBlob(value)) return null
  if (typeof value === "string") return capText(value, cellLimits.text).text
  if (typeof value === "boolean") return values === "stored" ? (value ? "1" : "0") : String(value)
  if (values === "stored") return numberText(value)
  const view = viewCell(value, column, formatTime)
  return view.kind === "time" || view.kind === "bool" || view.kind === "number" ? view.text : numberText(value)
}
