import { ChevronLeft, ChevronRight, KeyRound, Rows3 } from "lucide-react"
import { useId, useMemo, type ComponentProps, type KeyboardEvent, type MouseEvent, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { IconButton } from "../button"
import { formatCount } from "../data-display/table"
import { Empty } from "../empty"
import { LoadError } from "../load-error"
import { Skeleton } from "../skeleton"
import { Tag } from "../tag"
import {
  columnWidth,
  isEndAligned,
  makeTimeFormatter,
  viewCell,
  type CellValue,
  type CellView,
  type DataColumn,
} from "./cells"
import {
  cellId,
  clampCell,
  flipHorizontal,
  moveCell,
  pageRange,
  rangeAround,
  type GridCell,
  type RowRange,
} from "./grid-nav"

const maxRenderedRows = 500
const rowNumberWidth = 40

export interface DataGridProps extends Omit<ComponentProps<"div">, "children"> {
  label: string
  columns: readonly DataColumn[]
  rows: readonly (readonly CellValue[])[]
  offset?: number
  total?: number
  pageSize?: number
  pageStep?: number
  onRangeChange?: (range: RowRange) => void
  activeCell?: GridCell
  defaultActiveCell?: GridCell
  onActiveCellChange?: (cell: GridCell) => void
  timeZone?: string
  loading?: boolean
  error?: ReactNode
  onRetry?: () => void
  empty?: ReactNode
  primaryKeyLabel?: string
  previousLabel?: string
  nextLabel?: string
  rangeText?: (range: { from: string; to: string; total: string }) => string
  values?: DataGridValues
}

export type DataGridValues = "readable" | "stored"

const emptyIcon = <Rows3 />

const origin: GridCell = { row: 0, col: 0 }

function defaultRangeText({ from, to, total }: { from: string; to: string; total: string }) {
  return `Rows ${from}–${to} of ${total}`
}

function CellContent({ view, values }: { view: CellView; values: DataGridValues }) {
  const stored = values === "stored"
  switch (view.kind) {
    case "null":
      return <span className="font-mono text-2xs text-muted-foreground italic">NULL</span>
    case "number":
      return <span className="block truncate font-mono text-xs tabular-nums">{view.text}</span>
    case "bool":
      return (
        <span className="block truncate font-mono text-xs tabular-nums">
          {stored ? (view.text === "true" ? "1" : "0") : view.text}
        </span>
      )
    case "time":
      return (
        <span
          className="block truncate font-mono text-xs tabular-nums"
          title={stored ? view.iso : `${view.raw} · ${view.iso}`}
        >
          {stored ? view.raw : view.text}
        </span>
      )
    case "json":
      return (
        <span className="flex min-w-0 items-center gap-1.5">
          <Tag mono className="shrink-0">
            {"{ }"}
          </Tag>
          <span className="min-w-0 truncate font-mono text-label text-muted-foreground" dir="ltr" title={view.full}>
            {view.text}
          </span>
        </span>
      )
    case "blob":
      return (
        <span className="flex min-w-0 items-center gap-1.5" title={view.text}>
          <Tag mono className="shrink-0">
            BLOB
          </Tag>
          <span className="shrink-0 text-muted-foreground tabular-nums">{view.size}</span>
          {view.mime && (
            <span className="min-w-0 truncate text-muted-foreground" title={view.mime}>
              {view.mime}
            </span>
          )}
        </span>
      )
    case "text":
      return (
        <span className="block truncate" dir="auto" title={view.full}>
          {view.text}
        </span>
      )
    default:
      return null
  }
}

function cellFromTarget(target: EventTarget): GridCell | null {
  if (!(target instanceof Element)) return null
  const cell = target.closest("[data-row][data-col]")
  if (!cell) return null
  const row = Number(cell.getAttribute("data-row"))
  const col = Number(cell.getAttribute("data-col"))
  if (!Number.isInteger(row) || !Number.isInteger(col)) return null
  return { row, col }
}

function DataGrid({
  label,
  columns,
  rows,
  offset = 0,
  total,
  pageSize = 50,
  pageStep = 10,
  onRangeChange,
  activeCell,
  defaultActiveCell = origin,
  onActiveCellChange,
  timeZone = "UTC",
  loading = false,
  error,
  onRetry,
  empty = "No rows",
  primaryKeyLabel = "Primary key",
  previousLabel = "Previous rows",
  nextLabel = "Next rows",
  rangeText = defaultRangeText,
  values = "readable",
  className,
  ...props
}: DataGridProps) {
  const base = useId()
  const [current, setCurrent] = useControllable(activeCell, defaultActiveCell, onActiveCellChange)
  const formatTime = useMemo(() => makeTimeFormatter(timeZone), [timeZone])
  const start = Math.max(0, Math.trunc(Number.isFinite(offset) ? offset : 0))
  const slice = rows.slice(0, maxRenderedRows)
  const count = total !== undefined && Number.isFinite(total) ? Math.max(0, Math.trunc(total)) : start + slice.length
  const active = clampCell(current, { rows: count, cols: columns.length })
  const activeLoaded = active.row >= start && active.row < start + slice.length && columns.length > 0
  const width = rowNumberWidth + columns.reduce((sum, column) => sum + columnWidth(column), 0)
  const hasError = error !== undefined && error !== null && error !== false
  const keyed = columns.map((column, index) => ({ column, key: `${index}:${column.name}` }))

  const select = (next: GridCell) => {
    if (next.row !== active.row || next.col !== active.col) setCurrent(next)
  }

  const onKeyDown = (event: KeyboardEvent<HTMLTableElement>) => {
    const rtl = getComputedStyle(event.currentTarget).direction === "rtl"
    const next = moveCell(
      active,
      { key: flipHorizontal(event.key, rtl), ctrlKey: event.ctrlKey, metaKey: event.metaKey },
      { rows: count, cols: columns.length, pageRows: pageStep },
    )
    if (!next) return
    event.preventDefault()
    select(next)
    const range = rangeAround(next.row, start, slice.length, count, pageSize)
    if (range) {
      onRangeChange?.(range)
      return
    }
    event.currentTarget.ownerDocument
      .getElementById(cellId(base, next))
      ?.scrollIntoView({ block: "nearest", inline: "nearest" })
  }

  const onClick = (event: MouseEvent<HTMLTableElement>) => {
    const cell = cellFromTarget(event.target)
    if (cell) select(cell)
  }

  const previous = pageRange(start, count, pageSize, -1)
  const next = pageRange(start, count, pageSize, 1)
  const showFooter = count > 0 && !hasError
  const from = slice.length > 0 ? start + 1 : 0
  const to = start + slice.length

  return (
    <div data-slot="data-grid" className={cn("flex min-h-0 min-w-0 flex-col", className)} {...props}>
      {hasError ? (
        <LoadError description={error} onRetry={onRetry} />
      ) : (
        <div data-slot="data-grid-scroll" className="min-h-0 min-w-0 flex-1 overflow-auto">
          <table
            data-slot="data-grid-table"
            role="grid"
            aria-label={label}
            aria-rowcount={count + 1}
            aria-colcount={columns.length + 1}
            aria-busy={loading || undefined}
            aria-activedescendant={activeLoaded ? cellId(base, active) : undefined}
            tabIndex={0}
            onKeyDown={onKeyDown}
            onClick={onClick}
            className="table-fixed border-separate border-spacing-0 text-sm outline-none select-none focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring"
            style={{ width }}
          >
            <colgroup>
              <col style={{ width: rowNumberWidth }} />
              {keyed.map(({ column, key }) => (
                <col key={key} style={{ width: columnWidth(column) }} />
              ))}
            </colgroup>
            <thead>
              <tr role="row" aria-rowindex={1}>
                <th
                  role="columnheader"
                  aria-colindex={1}
                  scope="col"
                  className="sticky start-0 top-0 z-20 h-7.5 border-b border-border bg-background px-2.5 text-end text-label font-semibold text-muted-foreground"
                >
                  #
                </th>
                {keyed.map(({ column, key }, index) => (
                  <th
                    key={key}
                    role="columnheader"
                    aria-colindex={index + 2}
                    scope="col"
                    className="sticky top-0 z-10 h-7.5 border-b border-border bg-background px-2.5 text-start text-label font-semibold whitespace-nowrap text-muted-foreground"
                  >
                    <span className="flex min-w-0 items-center gap-1.25">
                      {column.primaryKey && (
                        <>
                          <KeyRound aria-hidden className="size-3 shrink-0 text-warn" />
                          <span className="sr-only">{primaryKeyLabel}</span>
                        </>
                      )}
                      <span className="min-w-0 truncate" title={column.name}>
                        {column.name}
                      </span>
                      {column.declaredType && (
                        <span className="min-w-0 shrink-0 truncate font-mono text-2xs font-medium text-muted-foreground">
                          {column.declaredType}
                        </span>
                      )}
                    </span>
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {loading && slice.length === 0
                ? Array.from({ length: 6 }, (_, index) => (
                    <tr key={index} role="row" data-slot="data-grid-placeholder">
                      <td role="rowheader" aria-colindex={1} className="h-8 border-b border-border px-2.5">
                        <Skeleton className="ms-auto w-5" />
                      </td>
                      {keyed.map(({ key }, col) => (
                        <td
                          key={key}
                          role="gridcell"
                          aria-colindex={col + 2}
                          className="h-8 border-b border-border px-2.5"
                        >
                          <Skeleton className="w-3/4" />
                        </td>
                      ))}
                    </tr>
                  ))
                : slice.map((row, index) => {
                    const rowIndex = start + index
                    return (
                      <tr
                        key={rowIndex}
                        role="row"
                        aria-rowindex={rowIndex + 2}
                        data-slot="data-grid-row"
                        className="group/row"
                      >
                        <td
                          role="rowheader"
                          aria-colindex={1}
                          className="sticky start-0 h-8 border-b border-border bg-background px-2.5 text-end text-muted-foreground tabular-nums"
                        >
                          {rowIndex + 1}
                        </td>
                        {keyed.map(({ column, key }, col) => {
                          const view = viewCell(row[col] ?? null, column, formatTime)
                          const isActive = rowIndex === active.row && col === active.col
                          return (
                            <td
                              key={key}
                              id={cellId(base, { row: rowIndex, col })}
                              role="gridcell"
                              aria-colindex={col + 2}
                              aria-selected={isActive}
                              data-row={rowIndex}
                              data-col={col}
                              data-kind={view.kind}
                              className={cn(
                                "h-8 cursor-cell overflow-hidden border-b border-border px-2.5 whitespace-nowrap",
                                isEndAligned(view) ? "text-end" : "text-start",
                                isActive ? "bg-primary-soft inset-ring-2 inset-ring-ring" : "group-hover/row:bg-hover",
                              )}
                            >
                              <CellContent view={view} values={values} />
                            </td>
                          )
                        })}
                      </tr>
                    )
                  })}
            </tbody>
          </table>
          {!loading && count === 0 && <Empty icon={emptyIcon} title={empty} />}
        </div>
      )}
      {showFooter && (
        <div
          data-slot="data-grid-footer"
          className="flex min-w-0 flex-wrap items-center gap-1 border-t border-border px-3 py-1.5 text-label text-muted-foreground"
        >
          <span aria-live="polite" className="min-w-0 flex-1 truncate tabular-nums">
            {rangeText({ from: formatCount(from), to: formatCount(to), total: formatCount(count) })}
          </span>
          {onRangeChange && (
            <>
              <IconButton
                size="sm"
                label={previousLabel}
                disabled={!previous}
                onClick={() => previous && onRangeChange(previous)}
              >
                <ChevronLeft className="rtl:-scale-x-100" />
              </IconButton>
              <IconButton size="sm" label={nextLabel} disabled={!next} onClick={() => next && onRangeChange(next)}>
                <ChevronRight className="rtl:-scale-x-100" />
              </IconButton>
            </>
          )}
        </div>
      )}
    </div>
  )
}

export { DataGrid }
