export function capItems<T>(items: readonly T[], max: number, fallback: number): { shown: T[]; hidden: number } {
  const limit = Number.isFinite(max) && max >= 1 ? Math.floor(max) : fallback
  if (items.length <= limit) return { shown: [...items], hidden: 0 }
  return { shown: items.slice(items.length - limit), hidden: items.length - limit }
}

export function capLeading<T>(items: readonly T[], max: number, fallback: number): { shown: T[]; hidden: number } {
  const limit = Number.isFinite(max) && max >= 1 ? Math.floor(max) : fallback
  if (items.length <= limit) return { shown: [...items], hidden: 0 }
  return { shown: items.slice(0, limit), hidden: items.length - limit }
}
