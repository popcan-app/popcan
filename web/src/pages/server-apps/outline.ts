/** Just enough of YAML to know where in a compose file a place is. It reads lines, never fails, and says nothing when it is not sure. */

const MAX_ROWS = 5_000

export interface Row {
  /** Where the line begins in the text */
  start: number
  text: string
  /** The column of a dash, -1 without one */
  dash: number
  /** The column of what stands first after the dash */
  column: number
  key?: string
  keyEnd: number
  /** What stands behind the name, without a remark */
  value: string
  blank: boolean
}

const isSpace = (c: string | undefined) => c === " " || c === "\t"

function keyIn(text: string, from: number): { key: string; end: number } | undefined {
  const quote = text[from]
  if (quote === '"' || quote === "'") {
    const end = text.indexOf(quote, from + 1)
    if (end < 0 || text[end + 1] !== ":" || !(end + 2 >= text.length || isSpace(text[end + 2]))) return undefined
    return { key: text.slice(from + 1, end), end: end + 1 }
  }
  if (quote === undefined || "[{#|>&*!%@`".includes(quote)) return undefined
  for (let i = from; i < text.length; i++) {
    if (text[i] === "#" && isSpace(text[i - 1])) return undefined
    if (text[i] === ":" && (i + 1 === text.length || isSpace(text[i + 1])))
      return { key: text.slice(from, i).trimEnd(), end: i }
  }
  return undefined
}

function valueOf(text: string, from: number): string {
  let quote = ""
  for (let i = from; i < text.length; i++) {
    const c = text[i] ?? ""
    if (quote) {
      if (c === quote) quote = ""
    } else if ((c === '"' || c === "'") && text.slice(from, i).trim() === "") quote = c
    else if (c === "#" && isSpace(text[i - 1])) return text.slice(from, i).trim()
  }
  return text.slice(from).trim()
}

function rowOf(line: string, start: number): Row {
  const text = line.endsWith("\r") ? line.slice(0, -1) : line
  let column = 0
  while (isSpace(text[column])) column++
  const blank = column === text.length || text[column] === "#"
  let dash = -1
  if (text[column] === "-" && (column + 1 === text.length || isSpace(text[column + 1]))) {
    dash = column
    column++
    while (isSpace(text[column])) column++
  }
  const found = blank ? undefined : keyIn(text, column)
  return {
    start,
    text,
    dash,
    column,
    key: found?.key,
    keyEnd: found?.end ?? column,
    value: found ? valueOf(text, found.end + 1) : valueOf(text, column),
    blank,
  }
}

export function rowsOf(text: string): Row[] {
  const rows: Row[] = []
  let start = 0
  for (const line of text.split("\n")) {
    rows.push(rowOf(line, start))
    start += line.length + 1
  }
  return rows
}

const isBlockText = (value: string) => value.startsWith("|") || value.startsWith(">")
const holdsMore = (value: string) => value === "" || value.startsWith("&") || value.startsWith("!")

/** The names above a place, with [] for an item of a list. Nothing inside a text of several lines. */
function namesAbove(rows: readonly Row[], at: number, column: number, dash: number): string[] | undefined {
  const names: string[] = []
  let limit = column
  let inList = false
  if (dash >= 0) {
    names.unshift("[]")
    limit = dash
    inList = true
  }
  for (let i = at - 1; i >= 0 && at - i <= MAX_ROWS && (limit > 0 || inList); i--) {
    const row = rows[i]
    if (!row || row.blank) continue
    if (row.key !== undefined && (row.column < limit || (inList && row.column === limit))) {
      if (isBlockText(row.value) || !holdsMore(row.value)) return undefined
      names.unshift(row.key)
      limit = row.column
      inList = false
    } else if (!(row.dash >= 0 && row.dash < limit)) {
      if (row.column < limit) return undefined
      continue
    }
    if (row.dash >= 0 && row.dash < limit) {
      names.unshift("[]")
      limit = row.dash
      inList = true
    }
  }
  return limit === 0 && !inList ? names : undefined
}

export interface Place {
  /** The names above it, with [] for an item of a list */
  above: string[]
  /** The name of this line, unless it is still being written */
  key?: string
  part: "key" | "value"
  /** Where the word at the place begins, and the word up to the place */
  from: number
  word: string
  /** The column names of this level begin at */
  column: number
  row: number
  item: boolean
}

function rowAt(rows: readonly Row[], offset: number): number {
  let low = 0
  let high = rows.length - 1
  while (low < high) {
    const middle = Math.ceil((low + high) / 2)
    if ((rows[middle]?.start ?? 0) <= offset) low = middle
    else high = middle - 1
  }
  return low
}

export function placeAt(text: string, offset: number): Place | undefined {
  const rows = rowsOf(text)
  const at = rowAt(rows, offset)
  const row = rows[at]
  if (!row) return undefined
  const column = offset - row.start
  if (row.text.trimStart().startsWith("#")) return undefined
  if (row.key !== undefined && column > row.keyEnd) {
    const above = namesAbove(rows, at, row.column, row.dash)
    if (!above) return undefined
    const before = row.text.slice(row.keyEnd + 1, column)
    const word = before.trimStart()
    if (word.includes(" ")) return undefined
    return {
      above,
      key: row.key,
      part: "value",
      from: offset - word.length,
      word,
      column: row.column,
      row: at,
      item: false,
    }
  }
  const first = Math.min(column, row.column)
  const empty = row.text.trim() === ""
  const item = row.dash >= 0 && column > row.dash
  const level = empty ? column : row.column
  const above = namesAbove(rows, at, level, item ? row.dash : -1)
  if (!above) return undefined
  const word = row.text.slice(first, column).trimStart()
  return { above, key: row.key, part: "key", from: offset - word.length, word, column: level, row: at, item }
}

/** The name in a line and what is above it, wherever in the line the cursor is. */
export function nameAt(text: string, offset: number): { path: string[]; from: number; to: number } | undefined {
  const rows = rowsOf(text)
  const at = rowAt(rows, offset)
  const row = rows[at]
  if (!row || row.blank) return undefined
  const above = namesAbove(rows, at, row.column, row.dash)
  if (!above) return undefined
  if (row.key === undefined)
    return above.length > 0 ? { path: above, from: row.start + row.column, to: row.start + row.text.length } : undefined
  return { path: [...above, row.key], from: row.start + row.column, to: row.start + row.keyEnd }
}

interface Block {
  row: number
  /** The last line that belongs to it */
  last: number
  /** The column its own names or dashes begin at, if it has any */
  inner?: number
}

function blockAt(rows: readonly Row[], at: number): Block {
  const head = rows[at]
  let last = at
  let inner: number | undefined
  if (!head) return { row: at, last }
  for (let i = at + 1; i < rows.length; i++) {
    const row = rows[i]
    if (!row || row.blank) continue
    const begins = row.dash >= 0 ? row.dash : row.column
    if (
      begins < head.column ||
      (begins === head.column && row.dash < 0) ||
      (begins === head.column && head.dash === begins)
    )
      break
    inner ??= begins
    last = i
  }
  return { row: at, last, inner }
}

function childOf(rows: readonly Row[], parent: Block | undefined, name: string): number | undefined {
  const first = parent ? parent.row + 1 : 0
  const last = parent ? parent.last : rows.length - 1
  const column = parent ? parent.inner : 0
  for (let i = first; i <= last; i++) {
    const row = rows[i]
    if (row && !row.blank && row.dash < 0 && row.column === column && row.key === name) return i
  }
  return undefined
}

const isListed = (rows: readonly Row[], block: Block) =>
  (rows.slice(block.row + 1).find((r) => !r.blank)?.dash ?? -1) >= 0

function find(rows: readonly Row[], path: readonly string[]): Block | undefined {
  let parent: Block | undefined
  for (const name of path) {
    const at = childOf(rows, parent, name)
    if (at === undefined) return undefined
    parent = blockAt(rows, at)
  }
  return parent
}

/** Whether what stands below a path is a list. */
export function listsBelow(text: string, path: readonly string[]): boolean {
  const rows = rowsOf(text)
  const block = find(rows, path)
  return block?.inner !== undefined && isListed(rows, block)
}

/** The names directly below a path, in their order. */
export function namesBelow(text: string, path: readonly string[]): string[] {
  const rows = rowsOf(text)
  const parent = find(rows, path)
  if (!parent && path.length > 0) return []
  const first = parent ? parent.row + 1 : 0
  const last = parent ? parent.last : rows.length - 1
  const column = parent ? parent.inner : 0
  return rows
    .slice(first, last + 1)
    .flatMap((r) => (!r.blank && r.dash < 0 && r.column === column && r.key !== undefined ? [r.key] : []))
}

/** What stands behind a name at the top of the file. */
export function topValue(text: string, name: string): string | undefined {
  const rows = rowsOf(text)
  const at = childOf(rows, undefined, name)
  return at === undefined ? undefined : rows[at]?.value.replace(/^(["'])(.*)\1$/, "$2")
}

/** The line a path stands in, from 1. */
export function lineOf(text: string, path: readonly string[]): number | undefined {
  const block = find(rowsOf(text), path)
  return block && block.row + 1
}

export interface Insert {
  at: number
  text: string
}

const indented = (lines: readonly string[], by: number) => lines.map((l) => (l === "" ? l : " ".repeat(by) + l))

/** Where to write lines below a path, with the names that are missing. Nothing when the file writes that part in one line. */
export function putBelow(text: string, path: readonly string[], lines: readonly string[]): Insert | undefined {
  const rows = rowsOf(text)
  let parent: Block | undefined
  let missing = path.length
  for (const [i, name] of path.entries()) {
    const at = childOf(rows, parent, name)
    if (at === undefined) {
      missing = i
      break
    }
    if (!holdsMore(rows[at]?.value ?? "")) return undefined
    parent = blockAt(rows, at)
  }
  const head = parent && rows[parent.row]
  const listed = missing === path.length && parent?.inner !== undefined && isListed(rows, parent)
  if (missing === path.length && parent?.inner !== undefined && listed !== lines[0]?.startsWith("- ")) return undefined
  let column = parent ? (parent.inner ?? (head?.column ?? 0) + 2) : 0
  const out: string[] = []
  for (const name of path.slice(missing)) {
    out.push(...indented([`${name}:`], column))
    column += 2
  }
  out.push(...indented(lines, column))
  const last = parent
    ? parent.last
    : Math.max(
        0,
        rows.findLastIndex((r) => r.text.trim() !== ""),
      )
  const end = rows[last]
  if (!end || (!parent && end.text.trim() === "")) return { at: end?.start ?? 0, text: `${out.join("\n")}\n` }
  const at = end.start + end.text.length
  const closes = at >= text.length ? "\n" : ""
  return { at, text: `\n${out.join("\n")}${closes}` }
}

export const inserted = (text: string, put: Insert) => text.slice(0, put.at) + put.text + text.slice(put.at)
