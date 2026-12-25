import { ApiError } from "../../api/request"

export const PHRASE_WORDS = 12
export const MAX_PHRASE = 1024

export function phraseWords(phrase: string): string[] {
  return phrase.slice(0, MAX_PHRASE).toLowerCase().split(/\s+/u).filter(Boolean)
}

export function phraseReady(phrase: string): boolean {
  return phrase.length <= MAX_PHRASE && phraseWords(phrase).length === PHRASE_WORDS
}

export function confirmPositions(random: () => number = Math.random): [number, number] {
  const a = Math.floor(random() * PHRASE_WORDS) % PHRASE_WORDS
  let b = Math.floor(random() * (PHRASE_WORDS - 1)) % (PHRASE_WORDS - 1)
  if (b >= a) b += 1
  return a < b ? [a, b] : [b, a]
}

export function confirmMatches(words: readonly string[], positions: readonly number[], answers: readonly string[]) {
  return positions.every((p, i) => {
    const want = words[p]
    return want !== undefined && (answers[i] ?? "").trim().toLowerCase() === want
  })
}

export type PhraseProblem =
  | { kind: "wordCount" }
  | { kind: "unknownWord"; position: number }
  | { kind: "checksum" }
  | { kind: "exists" }
  | { kind: "other" }

const REASON = /\((wordCount|unknownWord|checksum)(?::(\d{1,2}))?\)$/

export function phraseProblem(e: unknown): PhraseProblem {
  if (!(e instanceof ApiError)) return { kind: "other" }
  if (e.status === 409) return { kind: "exists" }
  if (e.status !== 422) return { kind: "other" }
  const m = REASON.exec(e.message)
  if (!m) return { kind: "wordCount" }
  if (m[1] === "unknownWord") {
    const position = Number(m[2])
    return position >= 1 && position <= PHRASE_WORDS ? { kind: "unknownWord", position } : { kind: "wordCount" }
  }
  return { kind: m[1] as "wordCount" | "checksum" }
}

export const DELETE_WORD = "delete"

export function deleteConfirmed(typed: string): boolean {
  return typed.length <= 64 && typed.trim().toLowerCase() === DELETE_WORD
}

export type ActionProblem = "phrase" | "busy" | "unpinned" | "gone" | "goneEither" | "notReady" | "other"

export interface ActionContext {
  pinned: boolean
  op: "merge" | "delete" | "export"
}

export function actionProblem(e: unknown, ctx: ActionContext = { pinned: true, op: "export" }): ActionProblem {
  if (!(e instanceof ApiError)) return "other"
  switch (e.status) {
    case 404:
      return "notReady"
    case 410:
      return ctx.op === "merge" ? "goneEither" : "gone"
    case 422:
      return "phrase"
    case 503:
      return ctx.pinned ? "busy" : "unpinned"
    default:
      return "other"
  }
}

export interface LocalExport {
  at: number
  epoch: number
}

export function knownExport(
  local: LocalExport | undefined,
  epoch: number,
  server: number | undefined,
): number | undefined {
  const mine = local && local.epoch === epoch ? local.at : 0
  return Math.max(mine, server ?? 0) || undefined
}

export const EXPORT_LIFETIME = 24 * 60 * 60

export type ExportState = { kind: "none" } | { kind: "pending"; since: number; until: number }

export function exportState(requestedAt: number | undefined, nowMs: number): ExportState {
  if (requestedAt === undefined || !Number.isFinite(requestedAt) || requestedAt <= 0) return { kind: "none" }
  const until = requestedAt + EXPORT_LIFETIME
  if (nowMs / 1000 >= until) return { kind: "none" }
  return { kind: "pending", since: Math.min(requestedAt, nowMs / 1000), until }
}

export const EXPORT_PATH = "/api/v1/link/id/export"
export const EXPORT_FILE = "popcan-id-export.json"
