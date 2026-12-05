export type SortDirection = "asc" | "desc"

export interface SortState {
  column: string
  direction: SortDirection
}

export function nextSort(current: SortState | null | undefined, column: string): SortState | null {
  if (!current || current.column !== column) return { column, direction: "asc" }
  if (current.direction === "asc") return { column, direction: "desc" }
  return null
}

export function ariaSortOf(current: SortState | null | undefined, column: string): "ascending" | "descending" | "none" {
  if (!current || current.column !== column) return "none"
  return current.direction === "asc" ? "ascending" : "descending"
}

export interface PageInfo {
  page: number
  pageCount: number
  from: number
  to: number
  total: number
  hasPrevious: boolean
  hasNext: boolean
}

function whole(value: number, min: number): number {
  if (!Number.isFinite(value)) return min
  return Math.max(min, Math.floor(value))
}

export function pageInfo(page: number, pageSize: number, total: number): PageInfo {
  const size = whole(pageSize, 1)
  const count = whole(total, 0)
  const pageCount = Math.max(1, Math.ceil(count / size))
  const current = Math.min(pageCount, whole(page, 1))
  const from = count === 0 ? 0 : (current - 1) * size + 1
  const to = Math.min(count, current * size)
  return {
    page: current,
    pageCount,
    from,
    to,
    total: count,
    hasPrevious: current > 1,
    hasNext: current < pageCount,
  }
}

export function selectionOf(rowIds: readonly string[], selected: readonly string[]): boolean | "indeterminate" {
  if (rowIds.length === 0) return false
  const chosen = new Set(selected)
  let count = 0
  for (const id of rowIds) if (chosen.has(id)) count += 1
  if (count === 0) return false
  return count === rowIds.length ? true : "indeterminate"
}

export function toggleAll(rowIds: readonly string[], selected: readonly string[]): string[] {
  const onPage = new Set(rowIds)
  if (selectionOf(rowIds, selected) === true) return selected.filter((id) => !onPage.has(id))
  return selectAll(rowIds, selected)
}

export function selectAll(rowIds: readonly string[], selected: readonly string[]): string[] {
  const kept = new Set(selected)
  return [...selected, ...rowIds.filter((id) => !kept.has(id))]
}

export function toggleOne(selected: readonly string[], id: string, checked: boolean): string[] {
  const without = selected.filter((other) => other !== id)
  return checked ? [...without, id] : without
}

export function formatCount(value: number, locale = "en-US"): string {
  if (!Number.isFinite(value)) return "0"
  return new Intl.NumberFormat(locale, { maximumFractionDigits: 0 }).format(Math.trunc(value))
}
