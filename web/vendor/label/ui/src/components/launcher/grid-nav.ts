export interface TileRect {
  x: number
  y: number
  width: number
  height: number
}

export type GridKey = "ArrowLeft" | "ArrowRight" | "ArrowUp" | "ArrowDown" | "Home" | "End"

const gridKeys = new Set<string>(["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "Home", "End"])

export function isGridKey(key: string): key is GridKey {
  return gridKeys.has(key)
}

function center(rect: TileRect): { cx: number; cy: number } {
  return { cx: rect.x + rect.width / 2, cy: rect.y + rect.height / 2 }
}

function sameRow(a: TileRect, b: TileRect): boolean {
  return Math.abs(center(a).cy - center(b).cy) < Math.max(1, Math.min(a.height, b.height) / 2)
}

export function nextTile(rects: readonly TileRect[], from: number, key: GridKey): number {
  if (rects.length === 0) return -1
  if (key === "Home") return 0
  if (key === "End") return rects.length - 1
  const origin = rects[from]
  if (!origin) return -1
  const { cx, cy } = center(origin)
  let best = from
  let bestRow = Number.POSITIVE_INFINITY
  let bestCol = Number.POSITIVE_INFINITY
  const tolerance = Math.max(0.5, origin.height / 2)

  for (let i = 0; i < rects.length; i++) {
    const rect = rects[i]
    if (i === from || !rect) continue
    const c = center(rect)
    const dx = c.cx - cx
    const dy = c.cy - cy
    const row = sameRow(origin, rect)
    let rowDistance: number
    if (key === "ArrowLeft" || key === "ArrowRight") {
      if (!row || (key === "ArrowLeft" ? dx >= 0 : dx <= 0)) continue
      rowDistance = 0
    } else {
      if (row || (key === "ArrowUp" ? dy >= 0 : dy <= 0)) continue
      rowDistance = Math.abs(dy)
    }
    const colDistance = Math.abs(dx)
    if (rowDistance < bestRow - tolerance || (Math.abs(rowDistance - bestRow) <= tolerance && colDistance < bestCol)) {
      best = i
      bestRow = rowDistance
      bestCol = colDistance
    }
  }
  return best
}
