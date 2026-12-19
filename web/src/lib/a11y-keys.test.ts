import { expect, test } from "bun:test"
import { parseShortcut, shortcutAction } from "./a11y-keys"

const press = (code: string, mods: Partial<Record<"ctrlKey" | "altKey" | "shiftKey" | "metaKey", boolean>> = {}) => ({
  ctrlKey: false,
  altKey: false,
  shiftKey: false,
  metaKey: false,
  code,
  ...mods,
})

test("shortcuts are read strictly", () => {
  expect(parseShortcut("Alt+Shift+B")).toEqual({ ctrl: false, alt: true, shift: true, meta: false, code: "KeyB" })
  expect(parseShortcut("Ctrl+Alt+7")?.code).toBe("Digit7")
  for (const bad of ["", "B", "Shift+B", "Shift+Alt+B", "Alt+Alt+B", "Alt+b", "Alt+Tab", "Hyper+B", undefined]) {
    expect(parseShortcut(bad)).toBeUndefined()
  }
})

test("the defaults are Alt+Shift with a letter, matched by the key's place", () => {
  expect(shortcutAction(press("KeyB", { altKey: true, shiftKey: true }), undefined)).toBe("back")
  expect(shortcutAction(press("KeyT", { altKey: true, shiftKey: true }), {})).toBe("view")
  expect(shortcutAction(press("KeyB", { altKey: true }), undefined)).toBeUndefined()
  expect(shortcutAction(press("KeyB", { altKey: true, shiftKey: true, ctrlKey: true }), undefined)).toBeUndefined()
})

test("the owner remaps or turns a shortcut off", () => {
  const prefs = { "a11y.keys.back": "Ctrl+Alt+1", "a11y.keys.home": "" }
  expect(shortcutAction(press("Digit1", { ctrlKey: true, altKey: true }), prefs)).toBe("back")
  expect(shortcutAction(press("KeyB", { altKey: true, shiftKey: true }), prefs)).toBeUndefined()
  expect(shortcutAction(press("KeyH", { altKey: true, shiftKey: true }), prefs)).toBeUndefined()
})
