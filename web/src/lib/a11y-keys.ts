import type { Prefs } from "./prefs"

export const SHORTCUT_ACTIONS = ["back", "home", "notifications", "recents", "view"] as const
export type ShortcutAction = (typeof SHORTCUT_ACTIONS)[number]

const DEFAULTS: Record<ShortcutAction, string> = {
  back: "Alt+Shift+B",
  home: "Alt+Shift+H",
  notifications: "Alt+Shift+N",
  recents: "Alt+Shift+R",
  view: "Alt+Shift+T",
}

const MODIFIERS = ["Ctrl", "Alt", "Shift", "Meta"] as const

export interface Shortcut {
  ctrl: boolean
  alt: boolean
  shift: boolean
  meta: boolean
  code: string
}

/** Reads "Alt+Shift+B": modifiers in this order, at least one besides Shift, then one letter or digit. */
export function parseShortcut(v: string | undefined): Shortcut | undefined {
  if (!v) return undefined
  const parts = v.split("+")
  const key = parts.pop() ?? ""
  let next = 0
  const on = new Set<string>()
  for (const m of parts) {
    const i = MODIFIERS.findIndex((x) => x === m)
    if (i < next) return undefined
    next = i + 1
    on.add(m)
  }
  if (!/^[A-Z0-9]$/.test(key) || ![...on].some((m) => m !== "Shift")) return undefined
  return {
    ctrl: on.has("Ctrl"),
    alt: on.has("Alt"),
    shift: on.has("Shift"),
    meta: on.has("Meta"),
    code: /\d/.test(key) ? `Digit${key}` : `Key${key}`,
  }
}

export function shortcutOf(prefs: Prefs | undefined, action: ShortcutAction): string {
  const v = prefs?.[`a11y.keys.${action}`]
  return v === undefined ? DEFAULTS[action] : v
}

export interface KeyLike {
  ctrlKey: boolean
  altKey: boolean
  shiftKey: boolean
  metaKey: boolean
  code: string
}

/** The action a key press stands for, matched by the key's place so it works on every layout. */
export function shortcutAction(e: KeyLike, prefs: Prefs | undefined): ShortcutAction | undefined {
  return SHORTCUT_ACTIONS.find((a) => {
    const s = parseShortcut(shortcutOf(prefs, a))
    return (
      s !== undefined &&
      s.code === e.code &&
      s.ctrl === e.ctrlKey &&
      s.alt === e.altKey &&
      s.shift === e.shiftKey &&
      s.meta === e.metaKey
    )
  })
}

/** Whether a key press is the shortcut v, by the key's place. */
export function isShortcut(e: KeyLike, v: string | undefined): boolean {
  const s = parseShortcut(v)
  return (
    s !== undefined &&
    s.code === e.code &&
    s.ctrl === e.ctrlKey &&
    s.alt === e.altKey &&
    s.shift === e.shiftKey &&
    s.meta === e.metaKey
  )
}
