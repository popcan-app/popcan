import {
  Button,
  DataGrid,
  Dialog,
  DialogContent,
  IconButton,
  Input,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  type GridCell,
} from "@popcan/ui"
import { ArrowLeft, Filter, ListTree, X } from "lucide-react"
import { useDeferredValue, useState } from "react"
import { viewsTable, type RowFilter, type TableColumn } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { toRows } from "../pages/agentdata-model"
import { useQuery } from "./use-query"
import { filterOf, gridColumns, opsFor, type FilterOp } from "./view-table"

/** Which table: that of a widget in the size it is shown in, or of a Wallet item by its key. */
export interface ViewTableRef {
  skill: string
  view: string
  title: string
  size?: "s" | "m" | "l" | "w"
  item?: string
}

const PAGE = 100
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

function Table({ of, parent, onOpen }: { of: ViewTableRef; parent?: unknown; onOpen: (key: unknown) => void }) {
  const [typed, setTyped] = useState("")
  const search = useDeferredValue(typed.trim())
  const [filter, setFilter] = useState<RowFilter[]>([])
  const [offset, setOffset] = useState(0)
  const [cell, setCell] = useState<GridCell>({ row: 0, col: 0 })
  const ask = {
    skill: of.skill,
    view: of.view,
    size: of.size,
    item: of.item,
    parent,
    search,
    filter,
    offset,
    limit: PAGE,
  }
  const q = useQuery(`view-table:${JSON.stringify(ask)}`, () => viewsTable(ask))
  const [shape, setShape] = useState(q.data)
  if (q.data && q.data !== shape) setShape(q.data)
  const page = q.data ?? shape
  const columns = page?.columns ?? []
  const restart = () => {
    setOffset(0)
    setCell({ row: 0, col: 0 })
  }
  const key = q.data?.keys?.[cell.row]
  const filters = columns.filter((c) => page?.filter?.includes(c.name))
  return (
    <div className="grid min-h-0 min-w-0 gap-2.5">
      {page?.search && (
        <Input
          type="search"
          aria-label={t("views.table.search")}
          placeholder={t("views.table.search")}
          maxLength={200}
          value={typed}
          onChange={(e) => {
            setTyped(e.target.value)
            restart()
          }}
        />
      )}
      {filters.length > 0 && filter.length < MAX_FILTERS && (
        <FilterRow
          columns={filters}
          onAdd={(f) => {
            setFilter((old) => [...old.filter((x) => filterKey(x) !== filterKey(f)), f])
            restart()
          }}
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
                onClick={() => {
                  setFilter((old) => old.filter((x) => x !== f))
                  restart()
                }}
              >
                <X />
              </IconButton>
            </li>
          ))}
        </ul>
      )}
      <div className="squircle h-96 min-w-0 overflow-hidden rounded-xl border border-border bg-surface">
        <DataGrid
          {...kitProps.dataGrid}
          className="h-full"
          label={page?.title ?? of.title}
          columns={gridColumns(columns)}
          rows={q.data ? toRows(q.data.rows) : []}
          offset={offset}
          total={page?.total ?? 0}
          pageSize={PAGE}
          onRangeChange={(r) => {
            setOffset(Math.max(0, Math.floor(r.start / PAGE) * PAGE))
            setCell({ row: 0, col: 0 })
          }}
          activeCell={cell}
          onActiveCellChange={setCell}
          loading={q.loading}
          error={q.error ? t("views.table.failed") : undefined}
          onRetry={q.reload}
          empty={t(search || filter.length > 0 ? "views.table.noMatch" : "views.table.empty")}
        />
      </div>
      {page?.keys && (
        <Button className="justify-self-start" disabled={key === undefined || key === null} onClick={() => onOpen(key)}>
          <ListTree aria-hidden />
          {t("views.table.openRow")}
        </Button>
      )}
    </div>
  )
}

export function ViewTableDialog({ of, onClose }: { of: ViewTableRef | undefined; onClose: () => void }) {
  return (
    <Dialog open={of !== undefined} onOpenChange={(open) => !open && onClose()}>
      {of && (
        <DialogContent {...kitProps.dialogContent} title={<bdi>{of.title}</bdi>} size="lg" showClose>
          <Tables of={of} />
        </DialogContent>
      )}
    </Dialog>
  )
}

function Tables({ of }: { of: ViewTableRef }) {
  const [parent, setParent] = useState<{ key: unknown }>()
  return (
    <div className="grid min-w-0 gap-2.5">
      {parent && (
        <Button variant="ghost" size="sm" className="justify-self-start" onClick={() => setParent(undefined)}>
          <ArrowLeft aria-hidden className="rtl:-scale-x-100" />
          {t("views.table.back")}
        </Button>
      )}
      <div className={parent ? "hidden" : "contents"}>
        <Table of={of} onOpen={(key) => setParent({ key })} />
      </div>
      {parent && <Table key={JSON.stringify(parent.key)} of={of} parent={parent.key} onOpen={() => undefined} />}
    </div>
  )
}
