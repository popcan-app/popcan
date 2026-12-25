export type ProblemSeverity = "error" | "warning" | "info"

export interface CodeProblem {
  id: string
  line: number
  column?: number
  severity: ProblemSeverity
  message: string
  file?: string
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
