import { useEffect, useState, type Dispatch, type SetStateAction } from "react"

const open = new Map<string, string>()
const kept = new Map<string, string>()

/** Says what the owner has typed and not sent yet, or nothing any more. */
export function noteText(key: string, text: string): void {
  kept.delete(key)
  if (text.trim()) open.set(key, text)
  else open.delete(key)
}

/** Holds every open text when a sign-in ends, before its page goes away. */
export function holdOpenText(): void {
  for (const [key, text] of open) kept.set(key, text)
}

export const hasOpenText = (): boolean => open.size > 0

export const hasKeptText = (): boolean => kept.size > 0

/** A text that a sign-in cut off comes back when its field is drawn again. */
export function useKeptText(key: string): [string, Dispatch<SetStateAction<string>>] {
  const [text, setText] = useState(() => kept.get(key) ?? "")
  useEffect(() => noteText(key, text), [key, text])
  useEffect(() => () => void open.delete(key), [key])
  return [text, setText]
}

export const testing = {
  clear: () => {
    open.clear()
    kept.clear()
  },
}
