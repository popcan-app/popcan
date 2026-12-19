import { expect } from "bun:test"

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && Object.getPrototypeOf(value) === Object.prototype
}

function invalidKeys(value: Record<string, unknown>, path: string): string[] {
  return Object.entries(value).flatMap(([key, item]) => {
    const at = `${path}.${key}`
    if (typeof item === "function") return []
    if (typeof item === "string") return item.trim() ? [] : [at]
    if (Array.isArray(item)) {
      return item.length > 0 && item.every((entry) => typeof entry === "string" && entry.trim()) ? [] : [at]
    }
    if (isPlainObject(item) && Object.keys(item).length > 0) return invalidKeys(item, at)
    return [at]
  })
}

export function labelConsts(module: Record<string, unknown>): Record<string, unknown> {
  return Object.fromEntries(
    Object.entries(module).filter(([name, value]) => /^[a-z][A-Za-z0-9]*Labels$/.test(name) && isPlainObject(value)),
  )
}

export function expectLabelConsts(consts: Record<string, unknown>): void {
  for (const [name, value] of Object.entries(consts)) {
    expect(isPlainObject(value)).toBe(true)
    expect(Object.keys(value as object).length).toBeGreaterThan(0)
    expect(invalidKeys(value as Record<string, unknown>, name)).toEqual([])
  }
}

export function escapeHtml(text: string): string {
  return text
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#x27;")
}
