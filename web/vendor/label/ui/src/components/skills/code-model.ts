export type ProblemSeverity = "error" | "warning" | "info"

export interface CodeProblem {
  id: string
  line: number
  column?: number
  severity: ProblemSeverity
  message: string
  file?: string
}

export interface LineMark {
  line: number
  severity: ProblemSeverity
  count: number
  messages: string[]
}

const rank: Record<ProblemSeverity, number> = { error: 3, warning: 2, info: 1 }

export function countLines(text: string): number {
  let lines = 1
  for (let index = 0; index < text.length; index += 1) {
    const char = text[index]
    if (char === "\n") lines += 1
    else if (char === "\r" && text[index + 1] !== "\n") lines += 1
  }
  return lines
}

export function lineAtOffset(text: string, offset: number): number {
  const end = Number.isFinite(offset) ? Math.max(0, Math.min(text.length, Math.floor(offset))) : 0
  return countLines(text.slice(0, end))
}

export function clampLine(line: number | undefined, count: number): number | null {
  if (line === undefined || !Number.isFinite(line) || count < 1) return null
  const whole = Math.floor(line)
  if (whole < 1 || whole > count) return null
  return whole
}

export function lineMarks(problems: readonly CodeProblem[], lineCount: number, maxMessages = 5): LineMark[] {
  const byLine = new Map<number, LineMark>()
  for (const problem of problems) {
    const line = clampLine(problem.line, lineCount)
    if (line === null) continue
    const mark = byLine.get(line)
    if (!mark) {
      byLine.set(line, { line, severity: problem.severity, count: 1, messages: [problem.message] })
      continue
    }
    mark.count += 1
    if (rank[problem.severity] > rank[mark.severity]) mark.severity = problem.severity
    if (mark.messages.length < maxMessages) mark.messages.push(problem.message)
  }
  return [...byLine.values()].toSorted((a, b) => a.line - b.line)
}

function placeKey(value: number | undefined): number {
  return value !== undefined && Number.isFinite(value) ? value : Number.MAX_SAFE_INTEGER
}

export function sortProblems(problems: readonly CodeProblem[]): CodeProblem[] {
  return problems.toSorted(
    (a, b) =>
      rank[b.severity] - rank[a.severity] ||
      (a.file ?? "").localeCompare(b.file ?? "", "en") ||
      placeKey(a.line) - placeKey(b.line) ||
      placeKey(a.column ?? 0) - placeKey(b.column ?? 0) ||
      a.id.localeCompare(b.id, "en"),
  )
}

export function problemCounts(problems: readonly CodeProblem[]): Record<ProblemSeverity, number> {
  const counts = { error: 0, warning: 0, info: 0 }
  for (const problem of problems) counts[problem.severity] += 1
  return counts
}
