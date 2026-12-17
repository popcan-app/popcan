import { faceChars, faceWidths } from "./widths"

export interface FaceType {
  size: number
  line: number
  weight: 400 | 600 | 700
  track: number
}

export const faceType = {
  hero: { size: 40, line: 44, weight: 700, track: -1.2 },
  big: { size: 28, line: 32, weight: 700, track: -0.7 },
  title: { size: 20, line: 24, weight: 600, track: -0.4 },
  row: { size: 15, line: 20, weight: 600, track: -0.2 },
  label: { size: 15, line: 20, weight: 400, track: -0.1 },
  small: { size: 13, line: 17, weight: 400, track: 0 },
  strong: { size: 13, line: 17, weight: 600, track: 0 },
  credit: { size: 9, line: 11, weight: 400, track: 0 },
} as const satisfies Record<string, FaceType>

export type FaceKind = keyof typeof faceType

const index = new Map(Array.from(faceChars, (char, position) => [char, position]))

const ignored = /^[\p{Mn}\p{Me}\p{Cf}]$/u
const wide =
  /^[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}\p{Script=Hangul}\p{Extended_Pictographic}　-〿＀-｠]$/u
const upper = /^\p{Lu}$/u

function advance(char: string, weight: FaceType["weight"]): number {
  const at = index.get(char)
  if (at !== undefined) return faceWidths[weight][at] ?? 650
  if (ignored.test(char)) return 0
  if (wide.test(char)) return 1040
  return upper.test(char) ? 800 : 660
}

export function measure(text: string, type: FaceType): number {
  let width = 0
  for (const char of text) width += (advance(char, type.weight) * type.size) / 1000 + type.track
  return Math.max(0, width)
}

export function countLines(text: string, type: FaceType, width: number): number {
  const room = Math.max(1, width - 1)
  const space = measure(" ", type)
  let lines = 1
  let x = 0
  for (const word of text.split(/\s+/)) {
    const w = measure(word, type)
    if (x > 0 && x + space + w > room) {
      lines += 1
      x = 0
    } else if (x > 0) x += space
    if (w > room) {
      x = 0
      for (const char of word) {
        const step = measure(char, type)
        if (x + step > room) {
          lines += 1
          x = 0
        }
        x += step
      }
    } else x += w
  }
  return lines
}
