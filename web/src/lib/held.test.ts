import { afterEach, expect, test } from "bun:test"
import { held } from "./held"

const real = globalThis.window
afterEach(() => {
  globalThis.window = real
})

test("typed text outlives the page that shows it, and closing the tab asks while it is unsaved", () => {
  const asks = new Set<unknown>()
  globalThis.window = {
    addEventListener: (_: string, l: unknown) => asks.add(l),
    removeEventListener: (_: string, l: unknown) => asks.delete(l),
  } as unknown as typeof window
  const texts = held<Readonly<Record<string, string>>>({}, (now) => Object.keys(now).length > 0)
  let heard = 0
  const leave = texts.subscribe(() => heard++)
  texts.change((now) => ({ ...now, "shop/index.ts": "x" }))
  leave()
  expect(texts.get()).toEqual({ "shop/index.ts": "x" })
  expect(asks.size).toBe(1)
  texts.change((now) => ({ ...now, "shop/b.ts": "y" }))
  expect(asks.size).toBe(1)
  texts.change(() => ({}))
  expect(asks.size).toBe(0)
  expect(heard).toBe(1)
})

test("a store with nothing unsaved leaves the question of another alone", () => {
  const asks = new Set<unknown>()
  globalThis.window = {
    addEventListener: (_: string, l: unknown) => asks.add(l),
    removeEventListener: (_: string, l: unknown) => asks.delete(l),
  } as unknown as typeof window
  const files = held("", (now) => now !== "")
  const skills = held("", (now) => now !== "")
  files.change(() => "typed")
  skills.change(() => "typed")
  skills.change(() => "")
  expect(asks.size).toBe(1)
  files.change(() => "")
  expect(asks.size).toBe(0)
})
