export type Random = () => number

export function hashText(text: string): number {
  let h = 2166136261
  for (const ch of text) h = Math.imul(h ^ (ch.codePointAt(0) ?? 0), 16777619) >>> 0
  return h
}

export function seeded(text: string): Random {
  let seed = (hashText(text) % 2147483646) + 1
  return () => (seed = (seed * 16807) % 2147483647) / 2147483647
}

export function seededFrom(seed: number): Random {
  let s = seed
  return () => (s = (s * 16807) % 2147483647) / 2147483647
}
