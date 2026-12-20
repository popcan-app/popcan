import { Button, DataGrid, Dialog, DialogContent, type GridCell } from "@popcan/ui"
import { ArrowLeft, ListTree } from "lucide-react"
import { useDeferredValue, useState } from "react"
import { viewsTable, type RowFilter } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { toRows } from "../pages/agentdata-model"
import { useQuery } from "./use-query"
import { gridColumns } from "./view-table"
import { TableTools } from "./view-table-tools"

/** Which table: that of a widget in the size it is shown in, of a Wallet item by its key or of a page by its id. */
export interface ViewTableRef {
  skill: string
  view: string
  title: string
  size?: "s" | "m" | "l" | "w"
  item?: string
  /** The params of the page the table is on, as the server keeps them. */
  params?: string
  /** The row whose child table is shown at once. */
  parent?: { key: unknown }
}

const PAGE = 100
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
    params: of.params || undefined,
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
  return (
    <div className="grid min-h-0 min-w-0 gap-2.5">
      <TableTools
        page={page}
        typed={typed}
        onTyped={(text) => {
          setTyped(text)
          restart()
        }}
        filter={filter}
        onFilter={(next) => {
          setFilter(next)
          restart()
        }}
      />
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
      {page?.opens && (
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
  if (of.parent) return <Table of={of} parent={of.parent.key} onOpen={() => undefined} />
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
