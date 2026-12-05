export interface HeaderEntry {
  name: string
  value: string
}

export const sensitiveHeaders: readonly string[] = [
  "authorization",
  "cookie",
  "proxy-authorization",
  "set-cookie",
  "x-api-key",
]

function compareNames(a: string, b: string): number {
  const left = a.toLowerCase()
  const right = b.toLowerCase()
  if (left < right) return -1
  if (left > right) return 1
  return 0
}

export function sortHeaders(headers: readonly HeaderEntry[]): HeaderEntry[] {
  return headers
    .map((header, index) => ({ header, index }))
    .toSorted((a, b) => compareNames(a.header.name, b.header.name) || a.index - b.index)
    .map(({ header }) => header)
}

export function isSensitiveHeader(name: string, sensitive: readonly string[] = sensitiveHeaders): boolean {
  const lower = name.trim().toLowerCase()
  return sensitive.some((entry) => entry.toLowerCase() === lower)
}
