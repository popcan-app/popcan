import { clip, isRecord, whole } from "./card-props"

const MAX_PATH = 600
const MAX_CODE = 32 << 10

export interface CodeData {
  path: string
  language: string
  code: string
  firstLine: number
  nextLine: number
  cut: boolean
  main: boolean
  readAt: number
}

/** The language a file's name says, for highlighting; the kit shows unknown ones as plain text. */
export function languageOf(path: string): string {
  const name = path.slice(path.lastIndexOf("/") + 1)
  const dot = name.lastIndexOf(".")
  return dot > 0 ? name.slice(dot + 1).toLowerCase() : ""
}

/** A file the agent read, as workspace_read's card says; undefined when it is not that card. */
export function readCode(raw: unknown): CodeData | undefined {
  const r = isRecord(raw) && isRecord(raw.card) ? raw.card : undefined
  const path = clip(r?.path, MAX_PATH)
  if (!r || !path || typeof r.code !== "string") return undefined
  const code = clip(r.code, MAX_CODE)
  return {
    path,
    language: languageOf(path),
    code,
    firstLine: Math.max(whole(r.firstLine), 1),
    nextLine: whole(r.nextLine),
    cut: r.cut === true || code !== r.code,
    main: r.main === true,
    readAt: whole(r.readAt),
  }
}
