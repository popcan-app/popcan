import { isRecord, texts, whole } from "./card-props"
import { readChangedFiles, readProblems, type CardProblem, type ChangedFile } from "./skill-diff-model"

const MAX_LIST = 20
const MAX_PATH = 600

export interface DiffData {
  files: readonly ChangedFile[]
  moreFiles: number
  changed: number
  conflicts: readonly string[]
  problems: readonly CardProblem[]
  moreProblems: number
  readAt: number
}

/** What an edit of the workspace changed, as workspace_edit's card says; undefined when it is not that card. */
export function readDiff(raw: unknown): DiffData | undefined {
  const r = isRecord(raw) && isRecord(raw.card) ? raw.card : undefined
  if (!r || !Array.isArray(r.files)) return undefined
  return {
    files: readChangedFiles(r.files),
    moreFiles: whole(r.moreFiles),
    changed: whole(r.changed),
    conflicts: texts(r.conflicts, MAX_LIST, MAX_PATH),
    problems: readProblems(r.problems),
    moreProblems: whole(r.moreProblems),
    readAt: whole(r.readAt),
  }
}
