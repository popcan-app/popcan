import type { ReleaseKey } from "./prefs"

export interface KeyLike {
  key: string
  code: string
  ctrlKey: boolean
  metaKey: boolean
  altKey: boolean
  shiftKey: boolean
}

export type ScreenKey = "start" | "release" | "forward" | "pass"

const RELEASE_CODES: Record<ReleaseKey, string> = {
  ctrlBracket: "BracketRight",
  ctrlBackquote: "Backquote",
  ctrlPeriod: "Period",
}

export function isReleaseKey(e: KeyLike, release: ReleaseKey): boolean {
  return e.ctrlKey && !e.metaKey && !e.altKey && !e.shiftKey && e.code === RELEASE_CODES[release]
}

/** What a key pressed on the phone's screen does: the screen takes the keyboard only after Enter and always gives it back. */
export function screenKey(
  e: KeyLike,
  s: { keys: boolean; active: boolean; release: ReleaseKey; forwardTab: boolean },
): ScreenKey {
  if (!s.keys) return "pass"
  const plain = !e.ctrlKey && !e.metaKey && !e.altKey && !e.shiftKey
  if (!s.active) return e.key === "Enter" && plain ? "start" : "pass"
  if (isReleaseKey(e, s.release)) return "release"
  if (e.key === "Tab" && !s.forwardTab) return "pass"
  return "forward"
}
