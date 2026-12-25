import { cn, DataTable, type DataTableColumn, type DataTableProps } from "@popcan/ui"
import { ChevronDown } from "lucide-react"
import { useId, useState } from "react"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { Lines } from "./page-parts"
import { useNarrow } from "./use-narrow"

type OpenTableProps<Row> = Pick<
  DataTableProps<Row>,
  "label" | "rows" | "getRowId" | "loading" | "empty" | "className"
> & {
  columns: DataTableColumn<Row>[]
  /** The column to compare rows by, which stays in the row on a narrow screen. */
  end: string
}

function OpenRow<Row>({
  row,
  index,
  columns,
  end,
}: {
  row: Row
  index: number
  columns: DataTableColumn<Row>[]
  end: string
}) {
  const [open, setOpen] = useState(false)
  const id = useId()
  const [name, ...others] = columns
  const last = others.find((c) => c.id === end)
  return (
    <li className="min-w-0">
      <button
        type="button"
        aria-expanded={open}
        aria-controls={open ? id : undefined}
        onClick={() => setOpen(!open)}
        className="-mx-2 flex min-h-14 w-[calc(100%+1rem)] min-w-0 items-center gap-3 rounded-lg px-2 py-2.5 text-start text-sm outline-hidden hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring"
      >
        <span className="min-w-0 flex-1">{name?.cell(row, index)}</span>
        {last && <span className="max-w-[45%] shrink-0 text-end tabular-nums">{last.cell(row, index)}</span>}
        <ChevronDown
          aria-hidden
          className={cn(
            "size-4 shrink-0 text-muted-foreground transition-transform motion-reduce:transition-none",
            open && "rotate-180",
          )}
        />
      </button>
      {open && (
        <dl id={id} className="grid grid-cols-2 gap-x-6 gap-y-3 pt-1 pb-4">
          {others
            .filter((c) => c.id !== end)
            .map((c) => (
              <div key={c.id} className="grid min-w-0 content-start gap-0.5">
                <dt className="text-xs text-muted-foreground">{c.header}</dt>
                <dd className="min-w-0 text-sm [overflow-wrap:anywhere]">{c.cell(row, index)}</dd>
              </div>
            ))}
        </dl>
      )}
    </li>
  )
}

/** A table for comparing, which is rows that open on a narrow screen. */
export function OpenTable<Row>({ columns, end, className, ...table }: OpenTableProps<Row>) {
  const narrow = useNarrow()
  if (!narrow)
    return (
      <DataTable
        {...kitProps.dataTable}
        {...table}
        columns={columns}
        layout="table"
        density="compact"
        className={className}
      />
    )
  if (table.rows.length === 0)
    return (
      <p role={table.loading ? "status" : undefined} className="py-3 text-sm text-muted-foreground">
        {table.loading ? t("app.loading") : table.empty}
      </p>
    )
  return (
    <Lines aria-label={table.label}>
      {table.rows.map((row, index) => (
        <OpenRow key={table.getRowId(row)} row={row} index={index} columns={columns} end={end} />
      ))}
    </Lines>
  )
}
