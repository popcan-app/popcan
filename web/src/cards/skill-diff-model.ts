import type { DiffLine } from "@popcan/ui"
import { clip, isRecord, records, texts, whole } from "./card-props"

const STATES = ["saved", "unsaved", "applied", "review", "refused", "diff"] as const
export type SkillDiffState = (typeof STATES)[number]
const FILE_STATES = ["added", "modified", "deleted"] as const
export type FileState = (typeof FILE_STATES)[number]
const TESTS = ["passed", "failed", "not-run"] as const

const MAX_FILES = 30
const MAX_LIST = 20
const MAX_TEXT = 600
const MAX_LINES = 400
const MAX_LINE = 1100
const HUNK = /^@@ -(\d{1,9})(?:,\d{1,9})? \+(\d{1,9})(?:,\d{1,9})? @@/

export interface ChangedFile {
  path: string
  status: FileState
  added: number
  removed: number
  lines: readonly DiffLine[]
  cut: boolean
}

export interface CardProblem {
  id: string
  where: string
  error: boolean
  message: string
}

export function readProblems(v: unknown): CardProblem[] {
  return records(v, MAX_LIST).map((p, i) => ({
    id: String(i),
    where: [clip(p.file, MAX_TEXT), whole(p.line) || ""].filter(Boolean).join(":"),
    error: p.error === true,
    message: clip(p.message, MAX_TEXT),
  }))
}

export function readChangedFiles(v: unknown): ChangedFile[] {
  const seen = new Set<string>()
  return records(v, MAX_FILES).flatMap((raw) => {
    const f = readChangedFile(raw)
    if (!f || seen.has(f.path)) return []
    seen.add(f.path)
    return [f]
  })
}

export interface SkillDiffData {
  slug: string
  state: SkillDiffState
  files: readonly ChangedFile[]
  moreFiles: number
  checked: boolean
  problems: readonly CardProblem[]
  moreProblems: number
  tests: (typeof TESTS)[number]
  failedTests: readonly string[]
  reasons: readonly string[]
  link: string
  readAt: number
}

/** The lines of a one-file unified patch, from its first hunk on. */
export function patchLines(patch: string): DiffLine[] {
  const out: DiffLine[] = []
  let oldNumber = 0
  let newNumber = 0
  let open = false
  for (const raw of patch.split("\n")) {
    if (out.length >= MAX_LINES) break
    const hunk = HUNK.exec(raw)
    if (hunk) {
      oldNumber = Number(hunk[1])
      newNumber = Number(hunk[2])
      open = true
      continue
    }
    if (!open || raw === "") continue
    const text = clip(raw.slice(1).replace(/\r$/, ""), MAX_LINE)
    if (raw.startsWith("+")) out.push({ kind: "add", text, newNumber: newNumber++ })
    else if (raw.startsWith("-")) out.push({ kind: "remove", text, oldNumber: oldNumber++ })
    else if (raw.startsWith(" ")) out.push({ kind: "context", text, oldNumber: oldNumber++, newNumber: newNumber++ })
  }
  return out
}

export function readChangedFile(raw: Record<string, unknown>): ChangedFile | undefined {
  const path = clip(raw.path, MAX_TEXT)
  const status = FILE_STATES.find((s) => s === raw.status)
  if (!path || !status) return undefined
  return {
    path,
    status,
    added: whole(raw.added),
    removed: whole(raw.removed),
    lines: patchLines(typeof raw.patch === "string" ? raw.patch : ""),
    cut: raw.cut === true,
  }
}

export function readSkillDiff(raw: unknown): SkillDiffData | undefined {
  const r = isRecord(raw) && isRecord(raw.card) ? raw.card : undefined
  const state = STATES.find((s) => s === r?.state)
  const slug = clip(r?.slug, 100)
  if (!r || !state || !slug) return undefined
  return {
    slug,
    state,
    files: readChangedFiles(r.files),
    moreFiles: whole(r.moreFiles),
    checked: r.checked === true,
    problems: readProblems(r.problems),
    moreProblems: whole(r.moreProblems),
    tests: TESTS.find((x) => x === r.tests) ?? "not-run",
    failedTests: texts(r.failedTests, MAX_LIST, MAX_TEXT),
    reasons: texts(r.reasons, MAX_LIST, MAX_TEXT),
    link: typeof r.link === "string" ? r.link : "",
    readAt: whole(r.readAt),
  }
}
