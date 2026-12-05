import { ApiError } from "../api/request"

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
