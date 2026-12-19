/**
 * The voice commands: a fixed grammar, read from the strings so that it can be translated, and the names on the
 * phone's screen. No model decides what a phrase means; a phrase that fits nothing does nothing.
 */

export const PHRASES = [
  "stop",
  "sleep",
  "wake",
  "back",
  "home",
  "recents",
  "notifications",
  "scrollUp",
  "scrollDown",
  "showNumbers",
  "hideNumbers",
  "showGrid",
  "hideGrid",
  "moreSquares",
  "fewerSquares",
  "deleteWord",
  "newLine",
  "send",
  "fillCode",
  "recognize",
  "reader",
] as const
export type Phrase = (typeof PHRASES)[number]

export const PREFIXES = ["tap", "longPress", "type", "confirm", "deny", "assist"] as const
export type Prefix = (typeof PREFIXES)[number]

export interface Grammar {
  phrases: Record<Phrase, string[]>
  prefixes: Record<Prefix, string[]>
  /** numbers[n] are the words for n, from zero to nineteen. */
  numbers: string[][]
  /** tens[n] are the words for n×10, from twenty to ninety; 0 and 1 are empty. */
  tens: string[][]
}

export interface Target {
  id: string
  name: string
}

export interface Screen {
  /** What can be tapped, in the order of the numbers it would get. */
  targets: readonly Target[]
  grid: boolean
  /** The owner's own voice commands for the app on the screen. */
  commands?: readonly string[]
}

export type Command =
  | { kind: Phrase }
  | { kind: "tapNumber"; number: number; long: boolean }
  | { kind: "tapName"; id: string; name: string; long: boolean }
  | { kind: "ambiguous"; ids: string[]; long: boolean }
  | { kind: "gridCell"; cell: number }
  | { kind: "type"; text: string }
  | { kind: "confirm"; code: string; allow: boolean }
  | { kind: "assist"; goal: string }
  | { kind: "appCommand"; index: number }
  | { kind: "none" }

/** Splits a translated list such as "go back | back" into its phrases. */
export function alternatives(s: string): string[] {
  return s
    .split("|")
    .map((p) => normalize(p))
    .filter((p) => p !== "")
}

export function grammarOf(t: {
  phrase: (p: Phrase) => string
  prefix: (p: Prefix) => string
  numbers: string
  tens: string
}): Grammar {
  const phrases = Object.fromEntries(PHRASES.map((p) => [p, alternatives(t.phrase(p))])) as Record<Phrase, string[]>
  const prefixes = Object.fromEntries(PREFIXES.map((p) => [p, alternatives(t.prefix(p))])) as Record<Prefix, string[]>
  return { phrases, prefixes, numbers: wordList(t.numbers), tens: wordList(t.tens) }
}

function wordList(s: string): string[][] {
  return s.split(",").map((n) => alternatives(n))
}

/** Lower case, letters and digits only, single spaces: what a speech model adds around words is gone. */
export function normalize(s: string): string {
  return s
    .normalize("NFKD")
    .replace(/\p{M}/gu, "")
    .toLowerCase()
    .replace(/[^\p{L}\p{N}]+/gu, " ")
    .trim()
}

export function levenshtein(a: string, b: string): number {
  if (a === b) return 0
  if (a.length === 0) return b.length
  if (b.length === 0) return a.length
  let prev = Array.from({ length: b.length + 1 }, (_, i) => i)
  for (let i = 1; i <= a.length; i++) {
    const row = [i]
    for (let j = 1; j <= b.length; j++) {
      const cost = a[i - 1] === b[j - 1] ? 0 : 1
      row.push(Math.min((row[j - 1] ?? 0) + 1, (prev[j] ?? 0) + 1, (prev[j - 1] ?? 0) + cost))
    }
    prev = row
  }
  return prev[b.length] ?? 0
}

const SOUNDS: [RegExp, string][] = [
  [/ph/g, "f"],
  [/ck/g, "k"],
  [/q/g, "k"],
  [/x/g, "ks"],
  [/c(?=[eiy])/g, "s"],
  [/c/g, "k"],
  [/z/g, "s"],
  [/v/g, "f"],
  [/b/g, "p"],
  [/d/g, "t"],
  [/g/g, "k"],
  [/w(?=[^aeiou]|$)/g, ""],
  [/h(?=[^aeiou]|$)/g, ""],
  [/(.)\1+/g, "$1"],
]

/** A rough sound of a word, so that a near miss of the speech model ("nest" for "next") still fits. */
export function phonetic(word: string): string {
  if (word === "" || /^\d+$/.test(word)) return word
  let s = word
  for (const [re, to] of SOUNDS) s = s.replace(re, to)
  const first = s[0] ?? ""
  return first + s.slice(1).replace(/[aeiouy]/g, "")
}

/** How alike two phrases are, from 0 to 1, by letters or by sound, whichever is closer. */
export function similarity(a: string, b: string): number {
  if (a === b) return 1
  if (a === "" || b === "") return 0
  const letters = 1 - levenshtein(a, b) / Math.max(a.length, b.length)
  const pa = a.split(" ").map(phonetic).join(" ")
  const pb = b.split(" ").map(phonetic).join(" ")
  const sound = pa === pb ? 0.95 : (1 - levenshtein(pa, pb) / Math.max(pa.length, pb.length, 1)) * 0.9
  return Math.max(letters, sound)
}

const FIXED = 0.8
const NAME = 0.72
const MARGIN = 0.08

function best(text: string, options: readonly string[]): number {
  let top = 0
  for (const o of options) top = Math.max(top, similarity(text, o))
  return top
}

function exact(word: string, lists: string[][]): number {
  return lists.findIndex((alts) => alts.includes(word))
}

/** The number in words or digits: "7", "seven", "twenty one". */
export function numberOf(text: string, g: Grammar): number | undefined {
  const t = normalize(text)
  if (/^\d{1,3}$/.test(t)) return Number(t)
  const words = t.split(" ")
  if (words.length === 1) {
    const n = exact(t, g.numbers)
    if (n >= 0) return n
    const ten = exact(t, g.tens)
    return ten >= 2 ? ten * 10 : undefined
  }
  if (words.length === 2) {
    const ten = exact(words[0] ?? "", g.tens)
    const one = exact(words[1] ?? "", g.numbers)
    if (ten >= 2 && one >= 1 && one <= 9) return ten * 10 + one
  }
  return undefined
}

/** The family of prefix a phrase starts with, the words of the prefix and the rest, letting the prefix be a little off. */
function split(text: string, g: Grammar): { prefix: Prefix; rest: string; n: number } | undefined {
  const words = text.split(" ")
  let found: { prefix: Prefix; rest: string; n: number; score: number } | undefined
  for (const prefix of PREFIXES) {
    for (const p of g.prefixes[prefix]) {
      const n = p.split(" ").length
      if (words.length <= n) continue
      const score = similarity(words.slice(0, n).join(" "), p) + n / 100
      if (score >= FIXED && (!found || score > found.score))
        found = { prefix, rest: words.slice(n).join(" "), n, score }
    }
  }
  return found
}

function byName(rest: string, screen: Screen, long: boolean): Command {
  const scored = screen.targets
    .map((t) => ({ t, score: similarity(rest, normalize(t.name)) }))
    .filter((x) => x.score >= NAME)
    .toSorted((a, b) => b.score - a.score)
  const top = scored[0]
  if (!top) return { kind: "none" }
  const close = scored.filter((x) => top.score - x.score < MARGIN)
  if (close.length > 1 && close.some((x) => normalize(x.t.name) !== normalize(top.t.name) || x.t.id !== top.t.id))
    return { kind: "ambiguous", ids: close.map((x) => x.t.id), long }
  return { kind: "tapName", id: top.t.id, name: top.t.name, long }
}

const digit = (n: number | undefined) => (n !== undefined && n >= 1 && n <= 9 ? String(n) : undefined)

/** The two digits of an approval's voice code, 1 to 9 each: "4 2", "four two", "42". */
export function codeOf(text: string, g: Grammar): string | undefined {
  const t = normalize(text)
  if (/^[1-9] ?[1-9]$/.test(t)) return t.replace(" ", "")
  const words = t.split(" ")
  if (words.length === 2) {
    const a = digit(numberOf(words[0] ?? "", g))
    const b = digit(numberOf(words[1] ?? "", g))
    if (a && b) return a + b
  }
  const n = numberOf(t, g)
  if (n !== undefined && n >= 11 && n <= 99 && n % 10 !== 0) return String(n)
  return undefined
}

export interface PersonalPhrase {
  said: string
  means: string
}

const PERSONAL = 0.86

/** What the owner means by a phrase they taught Popcan, or the phrase itself when it is none of theirs. */
export function personal(said: string, phrases: readonly PersonalPhrase[]): string {
  const text = normalize(said)
  let top: { means: string; score: number } | undefined
  for (const p of phrases) {
    const score = similarity(text, normalize(p.said))
    if (score >= PERSONAL && (!top || score > top.score)) top = { means: p.means, score }
  }
  return top ? top.means : said
}

/** The words after a prefix, as they were said. */
function restOf(said: string, n: number): string {
  return said
    .trim()
    .split(/\s+/)
    .filter((w) => normalize(w) !== "")
    .slice(n)
    .join(" ")
}

/**
 * What a phrase asks for. Stop comes first, always. While asleep only wake counts; the caller keeps that state and
 * drops everything but wake.
 */
export function match(said: string, g: Grammar, screen: Screen): Command {
  const text = normalize(said)
  if (text === "") return { kind: "none" }
  const scored = PHRASES.map((p) => ({ p, score: best(text, g.phrases[p]) })).toSorted((a, b) => b.score - a.score)
  const stop = scored.find((x) => x.p === "stop")
  if (stop && stop.score >= FIXED) return { kind: "stop" }
  const own = (screen.commands ?? [])
    .map((c, index) => ({ index, score: similarity(text, normalize(c)) }))
    .toSorted((a, b) => b.score - a.score)[0]
  if (own && own.score >= FIXED) return { kind: "appCommand", index: own.index }
  const top = scored[0]
  if (top && top.score >= FIXED && top.score > (scored[1]?.score ?? 0)) return { kind: top.p }
  const found = split(text, g)
  if (found?.prefix === "type") return { kind: "type", text: restOf(said, found.n) }
  if (found?.prefix === "assist") return { kind: "assist", goal: restOf(said, found.n) }
  if (found?.prefix === "confirm" || found?.prefix === "deny") {
    const code = codeOf(found.rest, g)
    return code ? { kind: "confirm", code, allow: found.prefix === "confirm" } : { kind: "none" }
  }
  if (found) {
    const long = found.prefix === "longPress"
    const n = numberOf(found.rest, g)
    if (n !== undefined) return { kind: "tapNumber", number: n, long }
    return byName(found.rest, screen, long)
  }
  const n = numberOf(text, g)
  if (n !== undefined)
    return screen.grid ? { kind: "gridCell", cell: n } : { kind: "tapNumber", number: n, long: false }
  return { kind: "none" }
}
