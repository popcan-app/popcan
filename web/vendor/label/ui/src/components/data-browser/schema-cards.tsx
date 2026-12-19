import { KeyRound, ListTree, Table2 } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { formatCount } from "../data-display/table"
import { Empty } from "../empty"
import { Tag } from "../tag"

export interface SchemaColumn {
  name: string
  declaredType?: string
  primaryKey?: boolean
  notNull?: boolean
}

export interface SchemaIndex {
  name: string
  columns: readonly string[]
  unique?: boolean
}

export interface SchemaTable {
  name: string
  rowCount?: number
  columns: readonly SchemaColumn[]
  indexes?: readonly SchemaIndex[]
}

export interface SchemaCardsLabels {
  rows: (count: string) => string
  primaryKey: string
  notNull: string
  indexes: string
  unique: string
  moreColumns: (hidden: number) => string
  moreTables: (hidden: number) => string
  empty: string
}

export const schemaCardsLabels: SchemaCardsLabels = {
  rows: (count) => `${count} rows`,
  primaryKey: "Primary key",
  notNull: "NOT NULL",
  indexes: "Indexes",
  unique: "unique",
  moreColumns: (hidden) => `+${hidden} more columns`,
  moreTables: (hidden) => `${hidden} more tables not shown`,
  empty: "No tables",
}

export interface SchemaCardsProps extends Omit<ComponentProps<"div">, "children"> {
  tables: readonly SchemaTable[]
  limit?: number
  columnLimit?: number
  empty?: ReactNode
  labels?: Partial<SchemaCardsLabels>
  headingAs?: "h2" | "h3" | "h4"
}

const emptyIcon = <ListTree />

function cap(value: number, fallback: number): number {
  return Math.max(1, Math.floor(Number.isFinite(value) ? value : fallback))
}

function SchemaCard({
  table,
  columnLimit,
  labels,
  Heading,
}: {
  table: SchemaTable
  columnLimit: number
  labels: SchemaCardsLabels
  Heading: "h2" | "h3" | "h4"
}) {
  const columns = table.columns.slice(0, columnLimit)
  const hiddenColumns = table.columns.length - columns.length
  const indexes = (table.indexes ?? []).slice(0, columnLimit)
  return (
    <section
      data-slot="schema-card"
      aria-label={table.name}
      className="min-w-0 overflow-hidden rounded-xl border border-border bg-surface"
    >
      <header className="flex min-w-0 items-center gap-2 border-b border-border bg-background px-2.5 py-2">
        <Table2 aria-hidden className="size-3.5 shrink-0" />
        <Heading className="min-w-0 flex-1 truncate font-mono text-xs font-bold" title={table.name}>
          {table.name}
        </Heading>
        {table.rowCount !== undefined && (
          <span className="shrink-0 text-sm text-muted-foreground tabular-nums">
            {labels.rows(formatCount(table.rowCount))}
          </span>
        )}
      </header>
      <ul className="grid min-w-0 py-0.5">
        {columns.map((column) => (
          <li
            key={column.name}
            data-slot="schema-column"
            className="grid min-w-0 grid-cols-[minmax(0,1fr)_auto_1.375rem] items-center gap-1.5 px-2.5 py-1 text-xs"
          >
            <span className="flex min-w-0 items-center gap-1">
              {column.primaryKey && (
                <>
                  <KeyRound aria-hidden className="size-3 shrink-0 text-warn" />
                  <span className="sr-only">{labels.primaryKey}</span>
                </>
              )}
              <span className="min-w-0 truncate font-mono" title={column.name}>
                {column.name}
              </span>
            </span>
            {column.declaredType ? (
              <Tag mono className="max-w-32">
                {column.declaredType}
              </Tag>
            ) : (
              <span />
            )}
            {column.notNull ? (
              <span title={labels.notNull} className="text-muted-foreground">
                <span aria-hidden>NN</span>
                <span className="sr-only">{labels.notNull}</span>
              </span>
            ) : (
              <span />
            )}
          </li>
        ))}
        {hiddenColumns > 0 && (
          <li className="px-2.5 text-xs text-muted-foreground tabular-nums">{labels.moreColumns(hiddenColumns)}</li>
        )}
      </ul>
      {indexes.length > 0 && (
        <div className="grid min-w-0 gap-0.5 border-t border-border px-2.5 py-1.5">
          <span className="text-2xs font-semibold text-muted-foreground">{labels.indexes}</span>
          <ul className="grid min-w-0 gap-0.5">
            {indexes.map((index) => (
              <li key={index.name} data-slot="schema-index" className="flex min-w-0 items-center gap-1.5 text-xs">
                <span
                  className="min-w-0 flex-1 truncate font-mono"
                  title={`${index.name} (${index.columns.join(", ")})`}
                >
                  {index.name} ({index.columns.slice(0, 32).join(", ")})
                </span>
                {index.unique && (
                  <Tag size="sm" tone="primary">
                    {labels.unique}
                  </Tag>
                )}
              </li>
            ))}
          </ul>
        </div>
      )}
    </section>
  )
}

function SchemaCards({
  tables,
  limit = 60,
  columnLimit = 200,
  empty,
  labels: labelOverrides,
  headingAs = "h3",
  className,
  ...props
}: SchemaCardsProps) {
  const labels = { ...schemaCardsLabels, ...labelOverrides }
  const shown = tables.slice(0, cap(limit, 60))
  const hidden = tables.length - shown.length
  return (
    <div
      data-slot="schema-cards"
      className={cn("grid min-w-0 grid-cols-[repeat(auto-fill,minmax(14rem,1fr))] gap-2.5", className)}
      {...props}
    >
      {shown.length === 0 && (
        <Empty className="col-span-full" icon={emptyIcon} title={empty === undefined ? labels.empty : empty} />
      )}
      {shown.map((table) => (
        <SchemaCard
          key={table.name}
          table={table}
          columnLimit={cap(columnLimit, 200)}
          labels={labels}
          Heading={headingAs}
        />
      ))}
      {hidden > 0 && (
        <p className="col-span-full text-xs text-muted-foreground tabular-nums">{labels.moreTables(hidden)}</p>
      )}
    </div>
  )
}

export { SchemaCards }
