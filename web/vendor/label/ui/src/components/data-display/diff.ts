export type DiffKind = "add" | "remove" | "context"

export interface DiffLine {
  kind: DiffKind
  text: string
  oldNumber?: number
  newNumber?: number
}

export interface LineDiff {
  lines: DiffLine[]
  exact: boolean
}

export function toLines(text: string): string[] {
  if (text.length === 0) return []
  const lines = text.split(/\r\n|\n|\r/)
  if (lines.at(-1) === "") lines.pop()
  return lines
}

function lcsTable(before: readonly string[], after: readonly string[]): Uint32Array {
  const width = after.length + 1
  const table = new Uint32Array((before.length + 1) * width)
  for (let i = before.length - 1; i >= 0; i -= 1) {
    for (let j = after.length - 1; j >= 0; j -= 1) {
      table[i * width + j] =
        before[i] === after[j]
          ? (table[(i + 1) * width + j + 1] ?? 0) + 1
          : Math.max(table[(i + 1) * width + j] ?? 0, table[i * width + j + 1] ?? 0)
    }
  }
  return table
}

export function diffLines(before: string, after: string, { maxLines = 1000 }: { maxLines?: number } = {}): LineDiff {
  const a = toLines(before)
  const b = toLines(after)
  const cap = Math.max(0, Math.floor(Number.isFinite(maxLines) ? maxLines : 0))
  let head = 0
  while (head < a.length && head < b.length && a[head] === b[head]) head += 1
  let tail = 0
  while (tail < a.length - head && tail < b.length - head && a[a.length - 1 - tail] === b[b.length - 1 - tail]) {
    tail += 1
  }
  const midA = a.slice(head, a.length - tail)
  const midB = b.slice(head, b.length - tail)
  const lines: DiffLine[] = []
  let oldNumber = 1
  let newNumber = 1
  const context = (text: string) =>
    lines.push({ kind: "context", text, oldNumber: oldNumber++, newNumber: newNumber++ })
  const remove = (text: string) => lines.push({ kind: "remove", text, oldNumber: oldNumber++ })
  const add = (text: string) => lines.push({ kind: "add", text, newNumber: newNumber++ })

  for (let i = 0; i < head; i += 1) context(a[i] ?? "")
  const exact = midA.length <= cap && midB.length <= cap
  if (exact) {
    const table = lcsTable(midA, midB)
    const width = midB.length + 1
    let i = 0
    let j = 0
    while (i < midA.length && j < midB.length) {
      if (midA[i] === midB[j]) {
        context(midA[i] ?? "")
        i += 1
        j += 1
      } else if ((table[(i + 1) * width + j] ?? 0) >= (table[i * width + j + 1] ?? 0)) {
        remove(midA[i] ?? "")
        i += 1
      } else {
        add(midB[j] ?? "")
        j += 1
      }
    }
    for (; i < midA.length; i += 1) remove(midA[i] ?? "")
    for (; j < midB.length; j += 1) add(midB[j] ?? "")
  } else {
    for (const text of midA) remove(text)
    for (const text of midB) add(text)
  }
  for (let i = a.length - tail; i < a.length; i += 1) context(a[i] ?? "")
  return { lines, exact }
}

export function diffStats(lines: readonly DiffLine[]): { added: number; removed: number } {
  let added = 0
  let removed = 0
  for (const line of lines) {
    if (line.kind === "add") added += 1
    else if (line.kind === "remove") removed += 1
  }
  return { added, removed }
}

export interface WordRange {
  start: number
  end: number
}

export interface WordDiffLimits {
  maxTokens?: number
  minShared?: number
}

const wordPattern = /\s+|[\p{L}\p{N}_]+|[^\s\p{L}\p{N}_]/gu

function wordTokens(text: string, max: number): string[] | undefined {
  const tokens: string[] = []
  for (const match of text.matchAll(wordPattern)) {
    if (tokens.length >= max) return undefined
    tokens.push(match[0])
  }
  return tokens
}

function changedRanges(tokens: readonly string[], kept: readonly boolean[]): WordRange[] {
  const ranges: WordRange[] = []
  let at = 0
  for (let index = 0; index < tokens.length; index += 1) {
    const length = tokens[index]?.length ?? 0
    if (!kept[index]) {
      const last = ranges.at(-1)
      if (last && last.end === at) last.end = at + length
      else ranges.push({ start: at, end: at + length })
    }
    at += length
  }
  return ranges
}

function compareTokens(
  before: string,
  after: string,
  a: readonly string[],
  b: readonly string[],
  minShared: number,
): { removed: WordRange[]; added: WordRange[] } | undefined {
  const table = lcsTable(a, b)
  const width = b.length + 1
  const keptA = Array.from({ length: a.length }, () => false)
  const keptB = Array.from({ length: b.length }, () => false)
  let shared = 0
  let i = 0
  let j = 0
  while (i < a.length && j < b.length) {
    if (a[i] === b[j]) {
      keptA[i] = true
      keptB[j] = true
      if ((a[i] ?? "").trim() !== "") shared += a[i]?.length ?? 0
      i += 1
      j += 1
    } else if ((table[(i + 1) * width + j] ?? 0) >= (table[i * width + j + 1] ?? 0)) i += 1
    else j += 1
  }
  const longer = Math.max(before.trim().length, after.trim().length)
  if (longer === 0 || shared / longer < minShared) return undefined
  return { removed: changedRanges(a, keptA), added: changedRanges(b, keptB) }
}

export function diffWords(
  before: string,
  after: string,
  { maxTokens = 400, minShared = 0.3 }: WordDiffLimits = {},
): { removed: WordRange[]; added: WordRange[] } | undefined {
  if (before === after) return { removed: [], added: [] }
  const a = wordTokens(before, maxTokens)
  const b = wordTokens(after, maxTokens)
  if (!a || !b || a.length === 0 || b.length === 0) return undefined
  return compareTokens(before, after, a, b, minShared)
}

export interface WordMarkLimits extends WordDiffLimits {
  maxPairs?: number
  maxCells?: number
}

export function wordMarks(
  lines: readonly DiffLine[],
  { maxPairs = 500, maxCells = 2_000_000, maxTokens = 400, minShared = 0.3 }: WordMarkLimits = {},
): Map<number, WordRange[]> {
  const marks = new Map<number, WordRange[]>()
  let pairs = 0
  let cells = 0
  let index = 0
  while (index < lines.length && pairs < maxPairs) {
    if (lines[index]?.kind !== "remove") {
      index += 1
      continue
    }
    const removeStart = index
    while (lines[index]?.kind === "remove") index += 1
    const addStart = index
    while (lines[index]?.kind === "add") index += 1
    const count = Math.min(addStart - removeStart, index - addStart)
    for (let offset = 0; offset < count && pairs < maxPairs; offset += 1) {
      pairs += 1
      const before = lines[removeStart + offset]?.text ?? ""
      const after = lines[addStart + offset]?.text ?? ""
      if (before === after) continue
      const a = wordTokens(before, maxTokens)
      const b = wordTokens(after, maxTokens)
      if (!a || !b || a.length === 0 || b.length === 0) continue
      cells += (a.length + 1) * (b.length + 1)
      if (cells > maxCells) return marks
      const words = compareTokens(before, after, a, b, minShared)
      if (!words) continue
      if (words.removed.length > 0) marks.set(removeStart + offset, words.removed)
      if (words.added.length > 0) marks.set(addStart + offset, words.added)
    }
  }
  return marks
}

export interface SplitSide {
  line: DiffLine
  index: number
}

export interface SplitRow {
  left?: SplitSide
  right?: SplitSide
}

export function splitRows(lines: readonly DiffLine[]): SplitRow[] {
  const rows: SplitRow[] = []
  let index = 0
  while (index < lines.length) {
    const line = lines[index]
    if (!line) break
    if (line.kind === "context") {
      rows.push({ left: { line, index }, right: { line, index } })
      index += 1
      continue
    }
    const run = (kind: DiffKind): SplitSide[] => {
      const sides: SplitSide[] = []
      for (let next = lines[index]; next?.kind === kind; next = lines[index]) {
        sides.push({ line: next, index })
        index += 1
      }
      return sides
    }
    const removed = run("remove")
    const added = run("add")
    if (removed.length === 0 && added.length === 0) {
      index += 1
      continue
    }
    for (let row = 0; row < Math.max(removed.length, added.length); row += 1) {
      rows.push({ left: removed[row], right: added[row] })
    }
  }
  return rows
}
