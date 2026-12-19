import { ChevronLeft, ChevronRight, KeyRound, Rows3 } from "lucide-react"
import {
  useId,
  useMemo,
  useRef,
  type ComponentProps,
  type KeyboardEvent,
  type MouseEvent,
  type PointerEvent,
  type ReactNode,
} from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { IconButton } from "../button"
import { MoreMenu } from "../more-menu"
import { CopyButton } from "../data-display/copy-button"
import { formatCount } from "../data-display/table"
import { Empty } from "../empty"
import { LoadError } from "../load-error"
import { Skeleton } from "../skeleton"
import { Tag } from "../tag"
import { cellCopyText } from "./cell-copy"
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
import {
  clampWidth,
  columnWidthLimits,
  resizeByDrag,
  resizeByKey,
  resolveWidths,
  withWidth,
  type WidthLimits,
} from "./column-resize"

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
  resizable?: boolean
  columnWidths?: readonly number[]
  defaultColumnWidths?: readonly number[]
  onColumnWidthsChange?: (widths: readonly number[]) => void
  minColumnWidth?: number
  maxColumnWidth?: number
  resizeLabel?: (column: DataColumn) => string
  columnMenuLabel?: (column: DataColumn) => string
  widerLabel?: string
  narrowerLabel?: string
  resetWidthLabel?: string
  onCopyCell?: (text: string, cell: GridCell) => void
  copied?: boolean
  copyLabel?: string
  copiedLabel?: string
}

export type DataGridValues = "readable" | "stored"

const emptyIcon = <Rows3 />

const origin: GridCell = { row: 0, col: 0 }

const noWidths: readonly number[] = []

export interface DataGridLabels {
  empty: string
  primaryKeyLabel: string
  previousLabel: string
  nextLabel: string
  rangeText: (range: { from: string; to: string; total: string }) => string
  resizeLabel: (column: DataColumn) => string
  columnMenuLabel: (column: DataColumn) => string
  widerLabel: string
  narrowerLabel: string
  resetWidthLabel: string
  copyLabel: string
  copiedLabel: string
}

export const dataGridLabels: DataGridLabels = {
  empty: "No rows",
  primaryKeyLabel: "Primary key",
  previousLabel: "Previous rows",
  nextLabel: "Next rows",
  rangeText: ({ from, to, total }) => `Rows ${from}–${to} of ${total}`,
  resizeLabel: (column) => `Resize ${column.name}`,
  columnMenuLabel: (column) => `Column ${column.name}`,
  widerLabel: "Wider",
  narrowerLabel: "Narrower",
  resetWidthLabel: "Reset width",
  copyLabel: "Copy cell",
  copiedLabel: "Copied",
}

function isRtl(element: Element) {
  return getComputedStyle(element).direction === "rtl"
}

interface Drag {
  index: number
  startX: number
  startWidth: number
  rtl: boolean
}

function ColumnResizer({
  column,
  index,
  width,
  limits,
  label,
  onResize,
  onDragStart,
  onDragMove,
  onDragEnd,
}: {
  column: DataColumn
  index: number
  width: number
  limits: Required<WidthLimits>
  label: string
  onResize: (index: number, width: number) => void
  onDragStart: (event: PointerEvent<HTMLDivElement>, index: number, width: number) => void
  onDragMove: (event: PointerEvent<HTMLDivElement>) => void
  onDragEnd: (event: PointerEvent<HTMLDivElement>) => void
}) {
  return (
    <div
      data-slot="data-grid-resizer"
      role="separator"
      aria-orientation="vertical"
      aria-label={label}
      aria-valuenow={width}
      aria-valuemin={limits.min}
      aria-valuemax={limits.max}
      tabIndex={0}
      onKeyDown={(event) => {
        const next = resizeByKey(
          width,
          { key: event.key, shiftKey: event.shiftKey, rtl: isRtl(event.currentTarget) },
          limits,
        )
        if (next === null) return
        event.preventDefault()
        event.stopPropagation()
        if (next !== width) onResize(index, next)
      }}
      onPointerDown={(event) => onDragStart(event, index, width)}
      onPointerMove={onDragMove}
      onPointerUp={onDragEnd}
      onPointerCancel={onDragEnd}
      onDoubleClick={() => onResize(index, clampWidth(columnWidth(column), limits))}
      onClick={(event) => event.stopPropagation()}
      className="absolute inset-y-0 -end-1 z-10 w-2 cursor-col-resize touch-none outline-hidden after:absolute after:inset-y-1.5 after:start-1/2 after:w-px after:bg-border hover:after:w-0.5 hover:after:bg-primary focus-visible:after:w-0.5 focus-visible:after:bg-ring"
    />
  )
}

export function columnWidthItems(
  width: number,
  column: DataColumn,
  limits: Required<WidthLimits>,
  labels: { wider: string; narrower: string; reset: string },
): { id: string; label: string; width: number; disabled: boolean }[] {
  const wider = clampWidth(width + columnWidthLimits.bigStep, limits)
  const narrower = clampWidth(width - columnWidthLimits.bigStep, limits)
  const reset = clampWidth(columnWidth(column), limits)
  return [
    { id: "wider", label: labels.wider, width: wider, disabled: wider === width },
    { id: "narrower", label: labels.narrower, width: narrower, disabled: narrower === width },
    { id: "reset", label: labels.reset, width: reset, disabled: reset === width },
  ]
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
  empty = dataGridLabels.empty,
  primaryKeyLabel = dataGridLabels.primaryKeyLabel,
  previousLabel = dataGridLabels.previousLabel,
  nextLabel = dataGridLabels.nextLabel,
  rangeText = dataGridLabels.rangeText,
  values = "readable",
  resizable = false,
  columnWidths,
  defaultColumnWidths = noWidths,
  onColumnWidthsChange,
  minColumnWidth,
  maxColumnWidth,
  resizeLabel = dataGridLabels.resizeLabel,
  columnMenuLabel = dataGridLabels.columnMenuLabel,
  widerLabel = dataGridLabels.widerLabel,
  narrowerLabel = dataGridLabels.narrowerLabel,
  resetWidthLabel = dataGridLabels.resetWidthLabel,
  onCopyCell,
  copied = false,
  copyLabel = dataGridLabels.copyLabel,
  copiedLabel = dataGridLabels.copiedLabel,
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
  const [storedWidths, setStoredWidths] = useControllable<readonly number[]>(
    columnWidths,
    defaultColumnWidths,
    onColumnWidthsChange,
  )
  const limitsMin = clampWidth(minColumnWidth ?? 48, { min: 16, max: 4000 })
  const limits = { min: limitsMin, max: clampWidth(maxColumnWidth ?? 800, { min: limitsMin, max: 4000 }) }
  const widths = resolveWidths(columns, storedWidths, limits)
  const drag = useRef<Drag | null>(null)
  const width = rowNumberWidth + widths.reduce((sum, value) => sum + value, 0)
  const activeValue = activeLoaded ? slice[active.row - start]?.[active.col] : undefined
  const activeColumn = activeLoaded ? columns[active.col] : undefined
  const copyText = activeColumn ? cellCopyText(activeValue ?? null, activeColumn, formatTime, values) : null
  const hasError = error !== undefined && error !== null && error !== false
  const keyed = columns.map((column, index) => ({ column, key: `${index}:${column.name}` }))

  const select = (next: GridCell) => {
    if (next.row !== active.row || next.col !== active.col) setCurrent(next)
  }

  const resize = (index: number, next: number) => setStoredWidths(withWidth(widths, index, next))

  const startDrag = (event: PointerEvent<HTMLDivElement>, index: number, from: number) => {
    if (event.button !== 0) return
    event.preventDefault()
    event.currentTarget.setPointerCapture(event.pointerId)
    drag.current = { index, startX: event.clientX, startWidth: from, rtl: isRtl(event.currentTarget) }
  }

  const moveDrag = (event: PointerEvent<HTMLDivElement>) => {
    const state = drag.current
    if (!state) return
    const next = resizeByDrag(state.startWidth, state.startX, event.clientX, state.rtl, limits)
    if (next !== widths[state.index]) resize(state.index, next)
  }

  const endDrag = (event: PointerEvent<HTMLDivElement>) => {
    if (event.currentTarget.hasPointerCapture(event.pointerId))
      event.currentTarget.releasePointerCapture(event.pointerId)
    drag.current = null
  }

  const onKeyDown = (event: KeyboardEvent<HTMLTableElement>) => {
    if (event.target !== event.currentTarget) return
    if (
      onCopyCell &&
      (event.ctrlKey || event.metaKey) &&
      !event.altKey &&
      !event.shiftKey &&
      event.key.toLowerCase() === "c"
    ) {
      if (copyText === null || !activeLoaded) return
      event.preventDefault()
      onCopyCell(copyText, active)
      return
    }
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
            className="table-fixed border-separate border-spacing-0 text-sm outline-hidden select-none focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring"
            style={{ width }}
          >
            <colgroup>
              <col style={{ width: rowNumberWidth }} />
              {keyed.map(({ key }, index) => (
                <col key={key} style={{ width: widths[index] }} />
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
                    {resizable && (
                      <ColumnResizer
                        column={column}
                        index={index}
                        width={widths[index] ?? limits.min}
                        limits={limits}
                        label={resizeLabel(column)}
                        onResize={resize}
                        onDragStart={startDrag}
                        onDragMove={moveDrag}
                        onDragEnd={endDrag}
                      />
                    )}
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
                      {resizable && (
                        <MoreMenu
                          data-slot="data-grid-column-menu"
                          label={columnMenuLabel(column)}
                          className="ms-auto shrink-0"
                          items={columnWidthItems(widths[index] ?? limits.min, column, limits, {
                            wider: widerLabel,
                            narrower: narrowerLabel,
                            reset: resetWidthLabel,
                          }).map((item) => ({
                            id: item.id,
                            label: item.label,
                            disabled: item.disabled,
                            onSelect: () => resize(index, item.width),
                          }))}
                        />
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
                      <td role="gridcell" aria-colindex={1} className="h-8 border-b border-border px-2.5">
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
          {onCopyCell && (
            <CopyButton
              copied={copied}
              copyLabel={copyLabel}
              copiedLabel={copiedLabel}
              aria-keyshortcuts="Control+C Meta+C"
              disabled={copyText === null}
              onClick={() => {
                if (copyText !== null) onCopyCell(copyText, active)
              }}
            />
          )}
          {onRangeChange && (
            <>
              <IconButton
                size="sm"
                label={previousLabel}
                aria-disabled={!previous || undefined}
                onClick={() => previous && onRangeChange(previous)}
              >
                <ChevronLeft className="rtl:-scale-x-100" />
              </IconButton>
              <IconButton
                size="sm"
                label={nextLabel}
                aria-disabled={!next || undefined}
                onClick={() => next && onRangeChange(next)}
              >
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
