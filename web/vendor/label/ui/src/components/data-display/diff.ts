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
