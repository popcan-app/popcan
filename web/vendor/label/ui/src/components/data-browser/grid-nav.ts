export interface GridCell {
  row: number
  col: number
}

export interface GridBounds {
  rows: number
  cols: number
  pageRows: number
}

export interface GridKeyInput {
  key: string
  ctrlKey?: boolean
  metaKey?: boolean
}

export interface RowRange {
  start: number
  end: number
}

function whole(value: number, fallback = 0): number {
  return Number.isFinite(value) ? Math.trunc(value) : fallback
}

function clamp(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, value))
}

export function clampCell(cell: GridCell, bounds: Pick<GridBounds, "rows" | "cols">): GridCell {
  const lastRow = Math.max(0, whole(bounds.rows) - 1)
  const lastCol = Math.max(0, whole(bounds.cols) - 1)
  return { row: clamp(whole(cell.row), 0, lastRow), col: clamp(whole(cell.col), 0, lastCol) }
}

export function moveCell(cell: GridCell, input: GridKeyInput, bounds: GridBounds): GridCell | null {
  const rows = Math.max(0, whole(bounds.rows))
  const cols = Math.max(0, whole(bounds.cols))
  if (rows === 0 || cols === 0) return null
  const page = Math.max(1, whole(bounds.pageRows, 1))
  const jump = Boolean(input.ctrlKey || input.metaKey)
  const from = clampCell(cell, { rows, cols })
  switch (input.key) {
    case "ArrowUp":
      return clampCell({ row: jump ? 0 : from.row - 1, col: from.col }, { rows, cols })
    case "ArrowDown":
      return clampCell({ row: jump ? rows - 1 : from.row + 1, col: from.col }, { rows, cols })
    case "ArrowLeft":
      return clampCell({ row: from.row, col: jump ? 0 : from.col - 1 }, { rows, cols })
    case "ArrowRight":
      return clampCell({ row: from.row, col: jump ? cols - 1 : from.col + 1 }, { rows, cols })
    case "Home":
      return { row: jump ? 0 : from.row, col: 0 }
    case "End":
      return { row: jump ? rows - 1 : from.row, col: cols - 1 }
    case "PageUp":
      return clampCell({ row: from.row - page, col: from.col }, { rows, cols })
    case "PageDown":
      return clampCell({ row: from.row + page, col: from.col }, { rows, cols })
    default:
      return null
  }
}

export function flipHorizontal(key: string, rtl: boolean): string {
  if (!rtl) return key
  if (key === "ArrowLeft") return "ArrowRight"
  if (key === "ArrowRight") return "ArrowLeft"
  return key
}

export function rangeAround(
  row: number,
  offset: number,
  loaded: number,
  total: number,
  pageSize: number,
): RowRange | null {
  const count = Math.max(0, whole(total))
  const size = Math.max(1, whole(pageSize, 1))
  const start = Math.max(0, whole(offset))
  const end = start + Math.max(0, whole(loaded))
  const target = clamp(whole(row), 0, Math.max(0, count - 1))
  if (count === 0 || (target >= start && target < end)) return null
  const nextStart = target < start ? Math.max(0, target - size + 1) : target
  const first = clamp(nextStart, 0, Math.max(0, count - size))
  return { start: first, end: Math.min(count, first + size) }
}

export function pageRange(offset: number, total: number, pageSize: number, direction: -1 | 1): RowRange | null {
  const count = Math.max(0, whole(total))
  const size = Math.max(1, whole(pageSize, 1))
  const start = Math.max(0, whole(offset))
  const next = direction === 1 ? start + size : start - size
  if (direction === 1 && next >= count) return null
  if (direction === -1 && start === 0) return null
  const first = clamp(next, 0, Math.max(0, count - 1))
  return { start: first, end: Math.min(count, first + size) }
}

export function cellId(base: string, cell: GridCell): string {
  return `${base}-r${cell.row}-c${cell.col}`
}
