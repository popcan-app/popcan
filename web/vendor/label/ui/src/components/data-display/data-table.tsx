import { ArrowDown, ArrowUp, ChevronLeft, ChevronRight, ChevronsUpDown } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { IconButton } from "../button"
import { Checkbox } from "../checkbox"
import { Empty } from "../empty"
import { Skeleton } from "../skeleton"
import { ariaSortOf, formatCount, nextSort, pageInfo, selectionOf, toggleAll, toggleOne, type SortState } from "./table"

export interface DataTableColumn<Row> {
  id: string
  header: string
  cell: (row: Row, index: number) => ReactNode
  sortable?: boolean
  headerHidden?: boolean
  align?: "start" | "end"
  mono?: boolean
  className?: string
}

export type DataTableLayout = "auto" | "table" | "cards"

export type DataTableDensity = "regular" | "compact"

export interface DataTablePaging {
  page: number
  pageSize: number
  total: number
  onPageChange: (page: number) => void
}

export interface DataTableLabels {
  empty: string
  selectAllLabel: string
  selectRowLabel: (position: number) => string
  previousLabel: string
  nextLabel: string
  rangeText: (range: { from: string; to: string; total: string }) => string
}

export const dataTableLabels: DataTableLabels = {
  empty: "No rows",
  selectAllLabel: "Select all rows",
  selectRowLabel: (position) => `Select row ${position}`,
  previousLabel: "Previous page",
  nextLabel: "Next page",
  rangeText: ({ from, to, total }) => `${from}–${to} of ${total}`,
}

export interface DataTableProps<Row> extends Omit<ComponentProps<"div">, "children"> {
  label: string
  columns: readonly DataTableColumn<Row>[]
  rows: readonly Row[]
  getRowId: (row: Row) => string
  sort?: SortState | null
  onSortChange?: (sort: SortState | null) => void
  selectedIds?: readonly string[]
  onSelectedIdsChange?: (ids: string[]) => void
  rowLabel?: (row: Row) => string
  selectRowLabel?: (position: number) => string
  paging?: DataTablePaging
  layout?: DataTableLayout
  density?: DataTableDensity
  loading?: boolean
  empty?: ReactNode
  locale?: string
  selectAllLabel?: string
  previousLabel?: string
  nextLabel?: string
  rangeText?: (range: { from: string; to: string; total: string }) => string
}

const layoutClass = {
  auto: {
    table: "@max-md:block",
    head: "@max-md:block",
    headRow: "@max-md:flex @max-md:flex-wrap @max-md:items-center @max-md:gap-1 @max-md:px-1 @max-md:pb-2",
    headCell: "@max-md:static @max-md:border-0 @max-md:bg-transparent @max-md:p-0 @max-md:data-[sortable=false]:hidden",
    body: "@max-md:grid @max-md:gap-2",
    row: "@max-md:grid @max-md:gap-1 @max-md:rounded-lg @max-md:bg-surface @max-md:p-3 @max-md:shadow-raise @max-md:data-[state=selected]:bg-selected",
    cell: "@max-md:grid @max-md:grid-cols-[minmax(0,2fr)_minmax(0,3fr)] @max-md:gap-3 @max-md:border-0 @max-md:p-0 @max-md:text-start @max-md:before:truncate @max-md:before:font-sans @max-md:before:text-xs @max-md:before:text-muted-foreground @max-md:before:content-[attr(data-label)]",
    select: "@max-md:flex @max-md:border-0 @max-md:p-0",
  },
  cards: {
    table: "block",
    head: "block",
    headRow: "flex flex-wrap items-center gap-1 px-1 pb-2",
    headCell: "static border-0 bg-transparent p-0 data-[sortable=false]:hidden",
    body: "grid gap-2",
    row: "grid gap-1 rounded-lg bg-surface p-3 shadow-raise data-[state=selected]:bg-selected",
    cell: "grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)] gap-3 border-0 p-0 text-start before:truncate before:font-sans before:text-xs before:text-muted-foreground before:content-[attr(data-label)]",
    select: "flex border-0 p-0",
  },
  table: { table: "", head: "", headRow: "", headCell: "", body: "", row: "", cell: "", select: "" },
} as const

const densityClass = {
  regular: {
    table: "text-sm",
    head: "h-7.5 px-2.5",
    select: "h-8 w-8 ps-2.5 pe-1",
    selectHead: "h-7.5 w-8 ps-2.5 pe-1",
    cell: "h-8 px-2.5 py-1",
    divider: "border-b",
  },
  compact: {
    table: "text-body",
    head: "px-3 py-2",
    select: "w-8 ps-3 pe-1 py-2",
    selectHead: "w-8 ps-3 pe-1 py-2",
    cell: "px-3 py-2",
    divider: "",
  },
} as const

const emptyClass = { auto: "@max-md:block", cards: "block", table: "" } as const

const sortIcons = { ascending: ArrowUp, descending: ArrowDown, none: ChevronsUpDown } as const

const defaultEmpty = <Empty title={dataTableLabels.empty} />

function DataTable<Row>({
  label,
  columns,
  rows,
  getRowId,
  sort,
  onSortChange,
  selectedIds,
  onSelectedIdsChange,
  rowLabel,
  selectRowLabel = dataTableLabels.selectRowLabel,
  paging,
  layout = "auto",
  density = "regular",
  loading = false,
  empty = defaultEmpty,
  locale = "en-US",
  selectAllLabel = dataTableLabels.selectAllLabel,
  previousLabel = dataTableLabels.previousLabel,
  nextLabel = dataTableLabels.nextLabel,
  rangeText = dataTableLabels.rangeText,
  className,
  ...props
}: DataTableProps<Row>) {
  const look = layoutClass[layout]
  const dense = densityClass[density]
  const rowDivider = (index: number) => (density === "compact" && index > 0 ? "border-t" : dense.divider)
  const selectable = onSelectedIdsChange !== undefined
  const selected = selectedIds ?? []
  const chosen = new Set(selected)
  const ids = rows.map(getRowId)
  const allState = selectionOf(ids, selected)
  const span = columns.length + (selectable ? 1 : 0)
  const info = paging ? pageInfo(paging.page, paging.pageSize, paging.total) : null
  const skeletonRows = Math.min(10, Math.max(1, paging?.pageSize ?? 5))

  return (
    <div
      data-slot="data-table"
      data-layout={layout}
      data-density={density}
      className={cn("@container flex min-w-0 flex-col", className)}
      {...props}
    >
      <div data-slot="data-table-scroll" className="min-h-0 min-w-0 flex-1 overflow-auto [scrollbar-width:thin]">
        <table
          aria-label={label}
          aria-busy={loading || undefined}
          className={cn("w-full min-w-0 border-separate border-spacing-0", dense.table, look.table)}
        >
          <thead className={look.head}>
            <tr className={look.headRow}>
              {selectable && (
                <th
                  scope="col"
                  className={cn(
                    "sticky top-0 z-10 border-b border-border bg-surface text-start",
                    dense.selectHead,
                    look.headCell,
                  )}
                >
                  <Checkbox
                    aria-label={selectAllLabel}
                    checked={allState}
                    disabled={ids.length === 0 || loading}
                    onCheckedChange={() => onSelectedIdsChange?.(toggleAll(ids, selected))}
                  />
                </th>
              )}
              {columns.map((column) => {
                const ariaSort = ariaSortOf(sort, column.id)
                const sortable = Boolean(column.sortable && onSortChange && !column.headerHidden)
                const SortIcon = sortIcons[ariaSort]
                return (
                  <th
                    key={column.id}
                    scope="col"
                    aria-sort={sortable ? ariaSort : undefined}
                    data-sortable={sortable}
                    className={cn(
                      "sticky top-0 z-10 min-w-0 border-b border-border bg-surface text-label font-semibold whitespace-nowrap text-muted-foreground",
                      dense.head,
                      column.align === "end" ? "text-end" : "text-start",
                      look.headCell,
                    )}
                  >
                    {column.headerHidden ? (
                      <span className="sr-only">{column.header}</span>
                    ) : sortable ? (
                      <button
                        type="button"
                        data-slot="data-table-sort"
                        onClick={() => onSortChange?.(nextSort(sort, column.id))}
                        className={cn(
                          "-mx-1.5 inline-flex min-h-6 max-w-full min-w-0 items-center gap-1 rounded-sm px-1.5 outline-hidden not-disabled:hover:bg-hover not-disabled:hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring",
                          ariaSort !== "none" && "text-foreground",
                          column.align === "end" && "flex-row-reverse",
                        )}
                      >
                        <span className="truncate" title={column.header}>
                          {column.header}
                        </span>
                        <SortIcon
                          aria-hidden
                          className={cn("size-3.5 shrink-0", ariaSort === "none" && "opacity-50")}
                        />
                      </button>
                    ) : (
                      <span className="block truncate" title={column.header}>
                        {column.header}
                      </span>
                    )}
                  </th>
                )
              })}
            </tr>
          </thead>
          <tbody className={look.body}>
            {loading
              ? Array.from({ length: skeletonRows }, (_, index) => (
                  <tr key={index} data-slot="data-table-row" data-state="loading" className={look.row}>
                    {Array.from({ length: span }, (__, cell) => (
                      <td key={cell} className={cn("border-border", dense.cell, rowDivider(index))}>
                        <Skeleton className={cell === 0 && selectable ? "size-4" : "w-3/4"} />
                      </td>
                    ))}
                  </tr>
                ))
              : rows.map((row, index) => {
                  const id = ids[index] ?? String(index)
                  const isSelected = chosen.has(id)
                  return (
                    <tr
                      key={id}
                      data-slot="data-table-row"
                      data-state={isSelected ? "selected" : undefined}
                      className={cn("hover:[&>td]:bg-hover data-[state=selected]:[&>td]:bg-primary-soft", look.row)}
                    >
                      {selectable && (
                        <td className={cn("border-border align-middle", dense.select, rowDivider(index), look.select)}>
                          <Checkbox
                            aria-label={rowLabel ? rowLabel(row) : selectRowLabel(index + 1)}
                            checked={isSelected}
                            onCheckedChange={(checked) =>
                              onSelectedIdsChange?.(toggleOne(selected, id, checked === true))
                            }
                          />
                        </td>
                      )}
                      {columns.map((column) => (
                        <td
                          key={column.id}
                          data-label={column.headerHidden ? undefined : column.header}
                          className={cn(
                            "min-w-0 border-border align-middle [overflow-wrap:break-word]",
                            dense.cell,
                            rowDivider(index),
                            column.align === "end" ? "text-end tabular-nums" : "text-start",
                            column.mono && "font-mono text-xs",
                            look.cell,
                            column.className,
                          )}
                        >
                          <div className="min-w-0">{column.cell(row, index)}</div>
                        </td>
                      ))}
                    </tr>
                  )
                })}
            {!loading && rows.length === 0 && (
              <tr data-slot="data-table-empty" className={emptyClass[layout]}>
                <td colSpan={span} className={emptyClass[layout]}>
                  {empty}
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
      {info && paging && (
        <div
          data-slot="data-table-footer"
          className="flex min-h-9 min-w-0 flex-wrap items-center gap-2 border-t border-border px-3 py-1 text-label text-muted-foreground"
        >
          <span aria-live="polite" className="min-w-0 flex-1 truncate tabular-nums">
            {rangeText({
              from: formatCount(info.from, locale),
              to: formatCount(info.to, locale),
              total: formatCount(info.total, locale),
            })}
          </span>
          <IconButton
            size="sm"
            label={previousLabel}
            disabled={!info.hasPrevious || loading}
            onClick={() => paging.onPageChange(info.page - 1)}
          >
            <ChevronLeft aria-hidden className="rtl:-scale-x-100" />
          </IconButton>
          <IconButton
            size="sm"
            label={nextLabel}
            disabled={!info.hasNext || loading}
            onClick={() => paging.onPageChange(info.page + 1)}
          >
            <ChevronRight aria-hidden className="rtl:-scale-x-100" />
          </IconButton>
        </div>
      )}
    </div>
  )
}

export { DataTable }
