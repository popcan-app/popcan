import { useEffect, useState, type Dispatch, type SetStateAction } from "react"

const STORE = "popcan.kept-text"
const STORE_CHARS = 100_000
const STORE_MS = 24 * 3_600_000

const open = new Map<string, string>()
const kept = new Map<string, string>()

const DIGITS = /\d(?:[\s-]?\d){3}/
const SAYS_SECRET = /pass(?:word|code|phrase|key)|secret|\bpin\b/i
const MAIL = /^[\w.+-]+@[\w-]+(?:\.[\w-]+)+$/
const LONG_WORD = 20

function maySecret(word: string): boolean {
  const bare = word.replace(/^[^\p{L}\p{N}]+|[^\p{L}\p{N}]+$/gu, "")
  if (bare.length >= LONG_WORD) return true
  if (MAIL.test(bare)) return false
  return /\p{L}/u.test(bare) && (/\d/.test(bare) ? bare.length >= 6 : /[^\p{L}\p{M}\p{N}'’./,:;()–—-]/u.test(bare))
}

/**
 * Whether a text may stand in the browser's storage, where it outlives the page. What looks like a password, a key or
 * a code stays in memory alone, and so does more than has to.
 */
export const mayStore = (text: string): boolean =>
  !DIGITS.test(text) && !SAYS_SECRET.test(text) && !text.split(/\s+/).some(maySecret)

const store = (): Storage | undefined => {
  try {
    return window.sessionStorage
  } catch {
    return undefined
  }
}

function save(): void {
  const texts = [...new Map([...kept, ...open])].filter(([, text]) => mayStore(text))
  const said = JSON.stringify({ at: Date.now(), texts })
  try {
    if (texts.length === 0 || said.length > STORE_CHARS) store()?.removeItem(STORE)
    else store()?.setItem(STORE, said)
  } catch {
    store()?.removeItem(STORE)
  }
}

function load(): void {
  try {
    const { at, texts } = JSON.parse(store()?.getItem(STORE) ?? "{}") as { at?: unknown; texts?: unknown }
    if (typeof at !== "number" || !Array.isArray(texts) || Math.abs(Date.now() - at) > STORE_MS) {
      store()?.removeItem(STORE)
      return
    }
    for (const pair of texts as unknown[]) {
      if (!Array.isArray(pair)) continue
      const [key, text] = pair as unknown[]
      if (typeof key === "string" && typeof text === "string") kept.set(key, text)
    }
  } catch {
    store()?.removeItem(STORE)
  }
}

if (typeof window !== "undefined") load()

/** Says what the owner has typed and not sent yet, or nothing any more. */
export function noteText(key: string, text: string): void {
  if (!text.trim() && !open.has(key) && !kept.has(key)) return
  kept.delete(key)
  if (text.trim()) open.set(key, text)
  else open.delete(key)
  save()
}

/** Holds every open text when a sign-in ends, before its page goes away. */
export function holdOpenText(): void {
  for (const [key, text] of open) kept.set(key, text)
}

/** Drops every text, here and in the browser's storage: the owner signs out or erases Popcan. */
export function forgetText(): void {
  open.clear()
  kept.clear()
  store()?.removeItem(STORE)
}

export const hasOpenText = (): boolean => open.size > 0

export const hasKeptText = (): boolean => kept.size > 0

export const keptText = (key: string): string => kept.get(key) ?? ""

/** The kept texts whose keys start like this, by the rest of the key. */
export const keptTexts = (prefix: string): Record<string, string> =>
  Object.fromEntries([...kept].filter(([k]) => k.startsWith(prefix)).map(([k, text]) => [k.slice(prefix.length), text]))

/** A text that a sign-in cut off or a reload interrupted comes back when its field is drawn again. */
export function useKeptText(key: string): [string, Dispatch<SetStateAction<string>>] {
  const [text, setText] = useState(() => keptText(key))
  useEffect(() => noteText(key, text), [key, text])
  useEffect(
    () => () => {
      open.delete(key)
      save()
    },
    [key],
  )
  return [text, setText]
}

export const testing = {
  clear: forgetText,
  /** What a reload leaves: only the storage. */
  reload: () => {
    open.clear()
    kept.clear()
    load()
  },
}
