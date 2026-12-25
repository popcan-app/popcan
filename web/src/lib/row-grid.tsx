import {
  Button,
  cellCopyText,
  CopyButton,
  DataGrid,
  Dialog,
  DialogContent,
  Empty,
  LoadError,
  makeTimeFormatter,
  viewCell,
  type CellValue,
  type DataColumn,
  type TimeFormatter,
} from "@popcan/ui"
import { useMemo, useState, type ComponentProps } from "react"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { copyText } from "./act"
import { Line, Lines } from "./page-parts"
import { useNarrow } from "./use-narrow"

type GridProps = ComponentProps<typeof DataGrid>
type Row = readonly CellValue[]

interface Reading {
  time: TimeFormatter
  values: GridProps["values"]
}

function textOf(row: Row, column: DataColumn, at: number, { time }: Reading): string {
  const view = viewCell(row[at] ?? null, column, time)
  return (view.kind === "null" ? "" : view.text) || t("agentdata.row.none")
}

/** The columns a row is known by: the first that is not its number, then two more. */
export function rowLine(columns: readonly DataColumn[]): number[] {
  const all = columns.map((_, at) => at)
  const named = all.filter((at) => !columns[at]?.primaryKey)
  return (named.length > 0 ? named : all).slice(0, 3)
}

function RowDialog({
  row,
  columns,
  reading,
  onClose,
}: {
  row: Row
  columns: readonly DataColumn[]
  reading: Reading
  onClose: () => void
}) {
  const [copied, setCopied] = useState<string>()
  const [title = 0] = rowLine(columns)
  const first = columns[title]
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent {...kitProps.dialogContent} title={first ? textOf(row, first, title, reading) : ""} showClose>
        <dl className="mb-3 divide-y divide-border border-y border-border">
          {columns.map((column, at) => {
            const value = row[at] ?? null
            const text = value === null ? undefined : cellCopyText(value, column, reading.time, reading.values)
            return (
              <div
                key={column.name}
                className="grid min-h-13 grid-cols-[minmax(0,1fr)_auto] content-center items-center gap-x-2 py-1.5"
              >
                <dt dir="auto" className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
                  {column.name}
                </dt>
                <dd
                  dir="auto"
                  className={
                    value === null
                      ? "col-start-1 text-sm text-muted-foreground"
                      : "col-start-1 max-h-60 overflow-y-auto text-sm whitespace-pre-wrap [overflow-wrap:anywhere]"
                  }
                >
                  {typeof value === "string" && value ? value : textOf(row, column, at, reading)}
                </dd>
                <dd className="col-start-2 row-span-2 row-start-1">
                  <CopyButton
                    copyLabel={t("agentdata.row.copy", { name: column.name })}
                    copiedLabel={t("data.cell.copied")}
                    copied={copied === column.name}
                    disabled={!text}
                    onClick={() => text && void copyText(text).then(() => setCopied(column.name))}
                  />
                </dd>
              </div>
            )
          })}
        </dl>
      </DialogContent>
    </Dialog>
  )
}

function RowList({
  label,
  columns,
  rows,
  offset = 0,
  total = rows.length,
  pageSize = rows.length,
  onRangeChange,
  loading,
  error,
  onRetry,
  empty,
  timeZone,
  values,
}: GridProps) {
  const reading = useMemo(
    () => ({ time: makeTimeFormatter(timeZone ?? new Intl.DateTimeFormat().resolvedOptions().timeZone), values }),
    [timeZone, values],
  )
  const [open, setOpen] = useState<number>()
  if (error) return <LoadError {...kitProps.loadError} onRetry={onRetry} />
  if (rows.length === 0)
    return loading ? (
      <p role="status" className="p-4 text-sm text-muted-foreground">
        {t("app.loading")}
      </p>
    ) : (
      <Empty title={empty} />
    )
  const [title = 0, second, last] = rowLine(columns)
  const text = (row: Row, at: number | undefined) => {
    const column = at === undefined ? undefined : columns[at]
    return at !== undefined && column ? textOf(row, column, at, reading) : undefined
  }
  const row = open === undefined ? undefined : rows[open]
  const go = (start: number) => onRangeChange?.({ start, end: Math.min(total, start + pageSize) })
  return (
    <section aria-label={label} className="grid min-h-0 min-w-0 flex-1 content-start gap-3 overflow-y-auto px-4 pb-14">
      <Lines className="border-t-0">
        {rows.map((one, at) => (
          <Line
            key={`${offset + at}`}
            title={text(one, title)}
            text={text(one, second)}
            end={<span className="line-clamp-2 text-xs">{text(one, last)}</span>}
            onOpen={() => setOpen(at)}
          />
        ))}
      </Lines>
      {total > rows.length && (
        <div className="flex min-w-0 flex-wrap items-center justify-between gap-2">
          <Button disabled={offset === 0 || loading} onClick={() => go(Math.max(0, offset - pageSize))}>
            {kitProps.dataGrid.previousLabel}
          </Button>
          <span role="status" className="text-xs text-muted-foreground tabular-nums">
            {kitProps.dataGrid.rangeText({
              from: String(offset + 1),
              to: String(offset + rows.length),
              total: String(total),
            })}
          </span>
          <Button disabled={offset + rows.length >= total || loading} onClick={() => go(offset + pageSize)}>
            {kitProps.dataGrid.nextLabel}
          </Button>
        </div>
      )}
      {row && <RowDialog row={row} columns={columns} reading={reading} onClose={() => setOpen(undefined)} />}
    </section>
  )
}

/** The rows of a table: a grid, and on a narrow screen a list whose rows open one by one. */
export function RowGrid(props: GridProps) {
  return useNarrow() ? <RowList {...props} /> : <DataGrid {...props} />
}
