import type { CodeProblem, ProblemSeverity } from "./code-model"

export type CodeLanguage = "typescript" | "json" | "markdown" | "plain"

export interface CodeDiagnostic {
  from: number
  to: number
  severity: ProblemSeverity
  message: string
}

export interface TextChange {
  from: number
  to: number
  insert: string
}

export interface CursorPosition {
  line: number
  column: number
}

const rank: Record<ProblemSeverity, number> = { error: 3, warning: 2, info: 1 }

function whole(value: number, fallback: number): number {
  return Number.isFinite(value) ? Math.floor(value) : fallback
}

function clamp(value: number, max: number): number {
  return Math.max(0, Math.min(max, value))
}

export function clampDiagnostics(
  diagnostics: readonly CodeDiagnostic[],
  docLength: number,
  maxDiagnostics = 500,
  maxMessage = 2000,
): CodeDiagnostic[] {
  const length = Math.max(0, whole(docLength, 0))
  const cap = Math.max(0, whole(maxDiagnostics, 0))
  const out: CodeDiagnostic[] = []
  for (const diagnostic of diagnostics) {
    if (!(diagnostic.severity in rank)) continue
    const from = clamp(whole(diagnostic.from, 0), length)
    const to = clamp(whole(diagnostic.to, from), length)
    const message =
      diagnostic.message.length > maxMessage ? `${diagnostic.message.slice(0, maxMessage)}…` : diagnostic.message
    out.push({ from: Math.min(from, to), to: Math.max(from, to), severity: diagnostic.severity, message })
  }
  return out.toSorted((a, b) => a.from - b.from || a.to - b.to || rank[b.severity] - rank[a.severity]).slice(0, cap)
}

function lineStarts(text: string): number[] {
  const starts = [0]
  for (let index = 0; index < text.length; index += 1) {
    const char = text[index]
    if (char === "\n") starts.push(index + 1)
    else if (char === "\r" && text[index + 1] !== "\n") starts.push(index + 1)
  }
  return starts
}

export function problemsToDiagnostics(text: string, problems: readonly CodeProblem[]): CodeDiagnostic[] {
  const starts = lineStarts(text)
  const out: CodeDiagnostic[] = []
  for (const problem of problems) {
    const line = whole(problem.line, 0)
    if (line < 1 || line > starts.length) continue
    const start = starts[line - 1] ?? 0
    const next = starts[line]
    const end = next === undefined ? text.length : next - (text[next - 2] === "\r" && text[next - 1] === "\n" ? 2 : 1)
    const column = problem.column === undefined ? undefined : whole(problem.column, 1)
    const from = column === undefined ? start : clamp(start + column - 1, end)
    const to = column === undefined ? end : wordEnd(text, from, end)
    out.push({ from, to, severity: problem.severity, message: problem.message })
  }
  return out
}

function wordEnd(text: string, from: number, end: number): number {
  let index = from
  while (index < end && /[\w$]/.test(text[index] ?? "")) index += 1
  return index === from ? Math.min(end, from + 1) : index
}

export function minimalChange(current: string, next: string): TextChange | null {
  if (current === next) return null
  const shortest = Math.min(current.length, next.length)
  let head = 0
  while (head < shortest && current.charCodeAt(head) === next.charCodeAt(head)) head += 1
  let tail = 0
  while (
    tail < shortest - head &&
    current.charCodeAt(current.length - 1 - tail) === next.charCodeAt(next.length - 1 - tail)
  ) {
    tail += 1
  }
  if (head > 0 && isHighSurrogate(current.charCodeAt(head - 1))) head -= 1
  if (tail > 0 && isLowSurrogate(current.charCodeAt(current.length - tail))) tail -= 1
  return { from: head, to: current.length - tail, insert: next.slice(head, next.length - tail) }
}

function isHighSurrogate(code: number): boolean {
  return code >= 0xd800 && code <= 0xdbff
}

function isLowSurrogate(code: number): boolean {
  return code >= 0xdc00 && code <= 0xdfff
}

export function editorWritable(readOnly: boolean | undefined, hasOnChange: boolean, length: number, maxLength: number) {
  const editable = readOnly === undefined ? hasOnChange : !readOnly
  return editable && length <= maxLength
}

export function acceptsEdit(previousLength: number, nextLength: number, maxLength: number): boolean {
  return nextLength <= maxLength || nextLength <= previousLength
}
