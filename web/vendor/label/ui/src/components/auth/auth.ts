export const phraseWordCount = 12
export const maxPhraseWords = 24
export const maxPublicIdLength = 64

export interface PhraseItem {
  number: number
  word: string
}

export function phraseItems(words: readonly string[]): PhraseItem[] {
  return words.slice(0, maxPhraseWords).map((word, index) => ({ number: index + 1, word: word.trim() }))
}

export function isPhraseLength(count: number, expected: number = phraseWordCount): boolean {
  return Number.isInteger(expected) && expected > 0 && count === expected
}

export type StepState = "complete" | "current" | "upcoming"

export function stepStates(count: number, current: number): StepState[] {
  const total = Number.isFinite(count) ? Math.max(0, Math.floor(count)) : 0
  const at = Number.isFinite(current) ? Math.floor(current) : 0
  return Array.from({ length: total }, (_, index) => (index < at ? "complete" : index === at ? "current" : "upcoming"))
}

function isIdChar(char: string): boolean {
  return (char >= "a" && char <= "z") || (char >= "A" && char <= "Z") || (char >= "0" && char <= "9")
}

export function publicIdGroups(id: string, size = 4): string[] {
  const step = Number.isFinite(size) && size >= 1 ? Math.floor(size) : 4
  let clean = ""
  for (let index = 0; index < id.length && clean.length < maxPublicIdLength; index += 1) {
    const char = id[index] ?? ""
    if (isIdChar(char)) clean += char
  }
  const groups: string[] = []
  for (let index = 0; index < clean.length; index += step) groups.push(clean.slice(index, index + step))
  return groups
}
