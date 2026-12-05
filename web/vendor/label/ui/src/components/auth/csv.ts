export type CsvDelimiter = "," | ";" | "\t"

export interface CsvLimits {
  maxLength?: number
  maxRows?: number
  maxColumns?: number
  maxCell?: number
  delimiter?: CsvDelimiter
}

export interface CsvTruncation {
  length: boolean
  rows: boolean
  columns: boolean
  cell: boolean
}

export interface CsvResult {
  rows: string[][]
  columns: number
  delimiter: CsvDelimiter
  truncated: CsvTruncation
  error: "unterminated-quote" | null
}

export const csvDefaults = {
  maxLength: 5_000_000,
  maxRows: 10_000,
  maxColumns: 64,
  maxCell: 4096,
} as const

const delimiters: readonly CsvDelimiter[] = [",", ";", "\t"]
const sniffLength = 4096

function cap(value: number | undefined, fallback: number): number {
  if (value === undefined || !Number.isFinite(value)) return fallback
  return Math.max(0, Math.floor(value))
}

export function detectDelimiter(text: string): CsvDelimiter {
  const counts = new Map<CsvDelimiter, number>(delimiters.map((d) => [d, 0]))
  let quoted = false
  const end = Math.min(text.length, sniffLength)
  for (let index = 0; index < end; index += 1) {
    const char = text[index]
    if (char === '"') quoted = !quoted
    else if (!quoted && (char === "\n" || char === "\r")) break
    else if (!quoted && (char === "," || char === ";" || char === "\t")) counts.set(char, (counts.get(char) ?? 0) + 1)
  }
  let best: CsvDelimiter = ","
  for (const delimiter of delimiters) {
    if ((counts.get(delimiter) ?? 0) > (counts.get(best) ?? 0)) best = delimiter
  }
  return best
}

export function parseCsv(input: string, limits: CsvLimits = {}): CsvResult {
  const maxLength = cap(limits.maxLength, csvDefaults.maxLength)
  const maxRows = cap(limits.maxRows, csvDefaults.maxRows)
  const maxColumns = cap(limits.maxColumns, csvDefaults.maxColumns)
  const maxCell = cap(limits.maxCell, csvDefaults.maxCell)
  const truncated: CsvTruncation = { length: false, rows: false, columns: false, cell: false }

  let text = input.startsWith("\uFEFF") ? input.slice(1) : input
  if (text.length > maxLength) {
    text = text.slice(0, maxLength)
    truncated.length = true
  }
  const delimiter = limits.delimiter ?? detectDelimiter(text)

  const rows: string[][] = []
  let columns = 0
  let row: string[] = []
  let cell = ""
  let cellUsed = false
  let quoted = false
  let afterQuote = false

  const pushCell = () => {
    if (row.length < maxColumns) row.push(cell)
    else truncated.columns = true
    cell = ""
    cellUsed = false
    afterQuote = false
  }

  const append = (char: string) => {
    if (cell.length < maxCell) cell += char
    else truncated.cell = true
    cellUsed = true
  }

  const pushRow = (): boolean => {
    pushCell()
    const blank = row.length <= 1 && (row[0] ?? "") === ""
    if (!blank) {
      if (rows.length >= maxRows) {
        truncated.rows = true
        return false
      }
      rows.push(row)
      if (row.length > columns) columns = row.length
    }
    row = []
    return true
  }

  let index = 0
  let stopped = false
  while (index < text.length) {
    const char = text[index] ?? ""
    if (quoted) {
      if (char === '"') {
        if (text[index + 1] === '"') {
          append('"')
          index += 2
          continue
        }
        quoted = false
        afterQuote = true
      } else {
        append(char)
      }
      index += 1
      continue
    }
    if (char === '"' && !cellUsed && !afterQuote) {
      quoted = true
      cellUsed = true
      index += 1
      continue
    }
    if (char === delimiter) {
      pushCell()
      index += 1
      continue
    }
    if (char === "\r" || char === "\n") {
      if (char === "\r" && text[index + 1] === "\n") index += 1
      index += 1
      if (!pushRow()) {
        stopped = true
        break
      }
      continue
    }
    append(char)
    index += 1
  }

  if (!stopped && (cellUsed || row.length > 0)) pushRow()

  return { rows, columns, delimiter, truncated, error: quoted ? "unterminated-quote" : null }
}

export function isTruncated(truncation: CsvTruncation): boolean {
  return truncation.length || truncation.rows || truncation.columns || truncation.cell
}

export function columnHeaders(
  rows: readonly (readonly string[])[],
  columns: number,
  hasHeader: boolean,
  fallback: (index: number) => string,
): string[] {
  const first = rows[0] ?? []
  return Array.from({ length: Math.max(0, columns) }, (_, index) => {
    const name = hasHeader ? (first[index] ?? "").trim() : ""
    return name === "" ? fallback(index) : name
  })
}

export function normalizeName(value: string): string {
  let out = ""
  const lower = value.toLowerCase()
  for (let index = 0; index < lower.length && out.length < 64; index += 1) {
    const char = lower[index] ?? ""
    if ((char >= "a" && char <= "z") || (char >= "0" && char <= "9")) out += char
  }
  return out
}

export interface CsvField {
  id: string
  label: string
  required?: boolean
  aliases?: readonly string[]
}

export function guessMapping(headers: readonly string[], fields: readonly CsvField[]): (string | null)[] {
  const taken = new Set<string>()
  return headers.map((header) => {
    const name = normalizeName(header)
    if (name === "") return null
    const match = fields.find(
      (field) =>
        !taken.has(field.id) &&
        [field.id, field.label, ...(field.aliases ?? [])].some((candidate) => normalizeName(candidate) === name),
    )
    if (!match) return null
    taken.add(match.id)
    return match.id
  })
}

export function missingFields(fields: readonly CsvField[], mapping: readonly (string | null)[]): CsvField[] {
  const mapped = new Set(mapping.filter((id): id is string => id !== null))
  return fields.filter((field) => field.required && !mapped.has(field.id))
}

export function assignField(
  mapping: readonly (string | null)[],
  column: number,
  fieldId: string | null,
): (string | null)[] {
  return mapping.map((current, index) => {
    if (index === column) return fieldId
    return fieldId !== null && current === fieldId ? null : current
  })
}
