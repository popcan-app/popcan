import { expect, test } from "bun:test"
import { isReleaseKey, screenKey, type KeyLike } from "./screen-keys"

const key = (k: string, code: string, mods: Partial<KeyLike> = {}): KeyLike => ({
  key: k,
  code,
  ctrlKey: false,
  metaKey: false,
  altKey: false,
  shiftKey: false,
  ...mods,
})

const idle = { keys: true, active: false, release: "ctrlBracket" as const, forwardTab: false }
const active = { ...idle, active: true }

test("the screen takes the keyboard only after a plain Enter", () => {
  expect(screenKey(key("a", "KeyA"), idle)).toBe("pass")
  expect(screenKey(key("Tab", "Tab"), idle)).toBe("pass")
  expect(screenKey(key("Enter", "Enter", { ctrlKey: true }), idle)).toBe("pass")
  expect(screenKey(key("Enter", "Enter"), idle)).toBe("start")
  expect(screenKey(key("Enter", "Enter"), { ...idle, keys: false })).toBe("pass")
})

test("there is always a way out", () => {
  expect(screenKey(key("Tab", "Tab"), active)).toBe("pass")
  expect(screenKey(key("Tab", "Tab", { shiftKey: true }), active)).toBe("pass")
  expect(screenKey(key("Tab", "Tab"), { ...active, forwardTab: true })).toBe("forward")
  expect(screenKey(key("]", "BracketRight", { ctrlKey: true }), { ...active, forwardTab: true })).toBe("release")
  expect(screenKey(key("Escape", "Escape"), active)).toBe("forward")
  expect(screenKey(key("a", "KeyA"), active)).toBe("forward")
})

test("the release key is matched by position, whatever the layout prints", () => {
  expect(isReleaseKey(key("+", "BracketRight", { ctrlKey: true }), "ctrlBracket")).toBe(true)
  expect(isReleaseKey(key("]", "BracketRight", { ctrlKey: true, shiftKey: true }), "ctrlBracket")).toBe(false)
  expect(isReleaseKey(key("]", "BracketRight", { metaKey: true }), "ctrlBracket")).toBe(false)
  expect(isReleaseKey(key("`", "Backquote", { ctrlKey: true }), "ctrlBackquote")).toBe(true)
  expect(isReleaseKey(key(".", "Period", { ctrlKey: true }), "ctrlPeriod")).toBe(true)
  expect(isReleaseKey(key("Escape", "Escape", { ctrlKey: true }), "ctrlBracket")).toBe(false)
})
