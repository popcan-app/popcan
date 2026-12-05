import { flipHorizontal, moveCell } from "../data-browser/grid-nav"

export interface GridIndexInput {
  key: string
  ctrlKey?: boolean
  metaKey?: boolean
  rtl?: boolean
}

export interface GridIndexBounds {
  count: number
  columns: number
  pageRows?: number
}

function whole(value: number | undefined, fallback: number): number {
  return value !== undefined && Number.isFinite(value) ? Math.trunc(value) : fallback
}

export function moveGridIndex(index: number, input: GridIndexInput, bounds: GridIndexBounds): number | null {
  const count = Math.max(0, whole(bounds.count, 0))
  if (count === 0) return null
  const columns = Math.min(count, Math.max(1, whole(bounds.columns, 1)))
  const rows = Math.ceil(count / columns)
  const from = Math.min(count - 1, Math.max(0, whole(index, 0)))
  const next = moveCell(
    { row: Math.floor(from / columns), col: from % columns },
    { key: flipHorizontal(input.key, Boolean(input.rtl)), ctrlKey: input.ctrlKey, metaKey: input.metaKey },
    { rows, cols: columns, pageRows: Math.max(1, whole(bounds.pageRows, 3)) },
  )
  if (!next) return null
  return Math.min(count - 1, next.row * columns + next.col)
}

export function columnsFromTops(tops: readonly number[]): number {
  const first = tops[0]
  if (first === undefined) return 1
  let columns = 0
  for (const top of tops) {
    if (Math.abs(top - first) > 1) break
    columns += 1
  }
  return Math.max(1, columns)
}
