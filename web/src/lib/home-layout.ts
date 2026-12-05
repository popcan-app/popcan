import type { HomeLayoutEntry, HomeWidget, HomeWidgets } from "../api/api.gen"

export function layoutOf(w: HomeWidgets): HomeLayoutEntry[] {
  return [
    ...w.items.map((x) => ({ id: x.id, size: x.size, tone: x.tone })),
    ...w.hidden.map((x) => ({ id: x.id, size: x.size, tone: x.tone, hidden: true })),
  ]
}

export function moveWidget(items: readonly HomeWidget[], index: number, by: number): HomeWidget[] {
  const to = index + by
  const out = [...items]
  if (index < 0 || index >= out.length || to < 0 || to >= out.length) return out
  const [moved] = out.splice(index, 1)
  if (moved) out.splice(to, 0, moved)
  return out
}
