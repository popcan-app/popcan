import { Button, IconButton, Input, Select, SelectContent, SelectItem, SelectTrigger } from "@popcan/ui"
import { Filter, X } from "lucide-react"
import { useState } from "react"
import type { RowFilter, TableColumn, TablePage } from "../api/api.gen"
import { t } from "../i18n"
import { filterOf, opsFor, type FilterOp } from "./view-table"

const MAX_FILTERS = 6

function FilterRow({ columns, onAdd }: { columns: readonly TableColumn[]; onAdd: (f: RowFilter) => void }) {
  const [name, setName] = useState(columns[0]?.name ?? "")
  const column = columns.find((c) => c.name === name) ?? columns[0]
  const ops = column ? opsFor(column.kind) : []
  const [picked, setPicked] = useState<FilterOp>()
  const [value, setValue] = useState("")
  if (!column) return null
  const op = ops.find((o) => o === picked) ?? ops[0] ?? "is"
  const next = filterOf(column, op, column.kind === "bool" ? value || "yes" : value)
  return (
    <form
      className="flex min-w-0 flex-wrap items-center gap-1.5"
      onSubmit={(e) => {
        e.preventDefault()
        if (!next) return
        onAdd(next)
        setValue("")
      }}
    >
      <Select
        value={column.name}
        onValueChange={(v) => {
          setName(v)
          setValue("")
        }}
      >
        <SelectTrigger aria-label={t("views.table.column")} className="w-auto" />
        <SelectContent>
          {columns.map((c) => (
            <SelectItem key={c.name} value={c.name}>
              <bdi>{c.label}</bdi>
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Select value={op} onValueChange={(v) => setPicked(ops.find((o) => o === v))}>
        <SelectTrigger aria-label={t("views.table.condition")} className="w-auto" />
        <SelectContent>
          {ops.map((o) => (
            <SelectItem key={o} value={o}>
              {t(`views.table.op.${o}`)}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      {op !== "empty" &&
        (column.kind === "bool" ? (
          <Select value={value || "yes"} onValueChange={setValue}>
            <SelectTrigger aria-label={t("views.table.value")} className="w-auto" />
            <SelectContent>
              <SelectItem value="yes">{t("views.table.yes")}</SelectItem>
              <SelectItem value="no">{t("views.table.no")}</SelectItem>
            </SelectContent>
          </Select>
        ) : (
          <Input
            aria-label={t("views.table.value")}
            className="w-40"
            type={column.kind === "date" || column.kind === "time" ? "date" : "text"}
            inputMode={column.kind === "number" ? "decimal" : undefined}
            maxLength={500}
            value={value}
            onChange={(e) => setValue(e.target.value)}
          />
        ))}
      <Button type="submit" size="sm" disabled={!next}>
        <Filter aria-hidden />
        {t("views.table.addFilter")}
      </Button>
    </form>
  )
}

const filterKey = (f: RowFilter) => JSON.stringify([f.column, f.op, f.value])

function filterText(f: RowFilter, columns: readonly TableColumn[]): string {
  const c = columns.find((x) => x.name === f.column)
  const label = c?.label ?? f.column
  if (f.op === "empty") return `${label}: ${t("views.table.op.empty")}`
  const value =
    typeof f.value === "boolean"
      ? t(f.value ? "views.table.yes" : "views.table.no")
      : typeof f.value === "number" && (c?.kind === "date" || c?.kind === "time")
        ? new Date(f.value * 1000).toLocaleDateString()
        : String(f.value)
  return `${label}: ${t(`views.table.op.${f.op}`)} ${value}`
}

/** The search and the filters of a table, as far as it has them. */
export function TableTools({
  page,
  typed,
  onTyped,
  filter,
  onFilter,
}: {
  page: TablePage | undefined
  typed: string
  onTyped: (text: string) => void
  filter: readonly RowFilter[]
  onFilter: (filter: RowFilter[]) => void
}) {
  const columns = page?.columns ?? []
  const filters = columns.filter((c) => page?.filter?.includes(c.name))
  return (
    <>
      {page?.search && (
        <Input
          type="search"
          aria-label={t("views.table.search")}
          placeholder={t("views.table.search")}
          maxLength={200}
          value={typed}
          onChange={(e) => onTyped(e.target.value)}
        />
      )}
      {filters.length > 0 && filter.length < MAX_FILTERS && (
        <FilterRow
          columns={filters}
          onAdd={(f) => onFilter([...filter.filter((x) => filterKey(x) !== filterKey(f)), f])}
        />
      )}
      {filter.length > 0 && (
        <ul className="flex min-w-0 flex-wrap gap-1.5" aria-label={t("views.table.filters")}>
          {filter.map((f) => (
            <li key={filterKey(f)} className="flex min-w-0 items-center gap-1 rounded-lg bg-muted ps-2 text-sm">
              <bdi className="truncate">{filterText(f, columns)}</bdi>
              <IconButton
                size="sm"
                label={t("views.table.removeFilter", { filter: filterText(f, columns) })}
                onClick={() => onFilter(filter.filter((x) => x !== f))}
              >
                <X />
              </IconButton>
            </li>
          ))}
        </ul>
      )}
    </>
  )
}
