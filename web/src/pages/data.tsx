import {
  AppIcon,
  Button,
  cellCopyText,
  CopyButton,
  DatabaseStack,
  DatabaseStackGrid,
  DataGrid,
  Empty,
  FileTabs,
  Input,
  InspectorBox,
  InspectorGroup,
  KeyValueList,
  KeyValueRow,
  LoadError,
  makeTimeFormatter,
  Panel,
  SchemaCards,
  SegmentedControl,
  SegmentedControlItem,
  SqlConsole,
  StatusDot,
  TableChips,
  Tag,
  ValueViewer,
  type CellValue,
  type DataColumn,
  type GridCell,
} from "@popcan/ui"
import { Database, Download, KeyRound, RefreshCw, Search } from "lucide-react"
import { useState, type ReactNode } from "react"
import {
  appsdataCopy,
  appsdataQuery,
  appsdataRows,
  appsdataTables,
  type AppsDataDatabase,
  type Table,
} from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { download } from "../lib/download"
import { bytes, when } from "../lib/format"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { useLocation } from "../lib/router"
import { PageShell } from "../shell/page-shell"
import { columnsOf, resultColumns, toRows } from "./agentdata-model"
import {
  appName,
  baseName,
  devicePath,
  downloadPath,
  fileLabels,
  filterStacks,
  groupsOf,
  refineColumns,
  targetOf,
  type Group,
  type Stack,
} from "./data-model"
import { listEveryAppsData } from "./nodes-model"

type View = "data" | "schema" | "sql"

const PAGE = 100
const firstCell: GridCell = { row: 0, col: 0 }
const timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone
const formatTime = makeTimeFormatter(timeZone)

const errText = (err: unknown) => (err instanceof Error && err.message ? err.message : t("app.error"))

function iconOf(stack: Stack, online: boolean, size: "sm" | "md" = "sm") {
  const src = online
    ? `/api/v1/devices/${encodeURIComponent(stack.device)}/apps/${encodeURIComponent(stack.app.package)}/icon`
    : undefined
  return <AppIcon name={appName(stack.app)} src={src} size={size} />
}

function ColumnRow({ column }: { column: DataColumn }) {
  return (
    <KeyValueRow
      label={
        <span className="inline-flex max-w-full min-w-0 items-center gap-1 font-mono text-xs text-foreground">
          {column.primaryKey ? (
            <KeyRound aria-label={t("data.column.primaryKey")} className="size-3.5 shrink-0 text-warn" />
          ) : null}
          <span className="min-w-0 truncate" dir="auto" title={column.name}>
            {column.name}
          </span>
        </span>
      }
      value={
        <span className="inline-flex max-w-full min-w-0 flex-wrap items-center justify-end gap-1">
          <Tag mono>{column.declaredType || column.type}</Tag>
          {column.type === "json" ? <Tag tone="primary">json</Tag> : null}
          {column.notNull ? <span className="text-muted-foreground">NOT NULL</span> : null}
        </span>
      }
    />
  )
}

interface InspectorProps {
  stack: Stack
  online: boolean
  db: AppsDataDatabase | undefined
  table: Table | undefined
  columns: DataColumn[]
  rows: CellValue[][]
  offset: number
  cell: GridCell
  view: View
  copied: boolean
  onCopy: (text: string) => void
  onRefreshed: () => void
}

function Inspector({
  stack,
  online,
  db,
  table,
  columns,
  rows,
  offset,
  cell,
  view,
  copied,
  onCopy,
  onRefreshed,
}: InspectorProps) {
  const now = useNow(60_000)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const column = view === "data" ? columns[cell.col] : undefined
  const value = column ? rows[cell.row - offset]?.[cell.col] : undefined
  const text = column ? cellCopyText(value ?? null, column, formatTime, "stored") : null
  const copiedAt = stack.app.copiedAt ?? 0
  const refresh = () => {
    setBusy(true)
    setError(undefined)
    appsdataCopy({ id: stack.device, package: stack.app.package })
      .then(onRefreshed)
      .catch((err: unknown) => setError(errText(err)))
      .finally(() => setBusy(false))
  }
  const save = () => {
    if (!db) return
    setError(undefined)
    download(downloadPath(stack.device, stack.app.package, db.path), baseName(db.path)).catch((err: unknown) =>
      setError(errText(err)),
    )
  }
  return (
    <div className="grid min-w-0 content-start">
      <InspectorGroup
        title={column ? t("data.cell.title", { column: column.name, row: cell.row + 1 }) : t("data.cell.titleEmpty")}
      >
        <InspectorBox>
          <ValueViewer
            {...kitProps.valueViewer}
            column={column}
            value={value}
            timeZone={timeZone}
            actions={
              <CopyButton
                {...kitProps.copyButton}
                copied={copied}
                copyLabel={t("data.cell.copy")}
                copiedLabel={t("data.cell.copied")}
                disabled={text === null}
                onClick={() => {
                  if (text !== null) onCopy(text)
                }}
              />
            }
          />
        </InspectorBox>
      </InspectorGroup>
      {table && (
        <>
          <InspectorGroup title={t("data.columns.title", { table: table.name })}>
            <KeyValueList>
              {columns.map((c) => (
                <ColumnRow key={c.name} column={c} />
              ))}
            </KeyValueList>
          </InspectorGroup>
          <InspectorGroup title={t("data.indexes.title")}>
            <InspectorBox>
              {table.indexes.length ? (
                table.indexes.map((x) => (
                  <div
                    key={x.name}
                    className="min-w-0 truncate font-mono text-xs"
                    dir="auto"
                    title={`${x.name} (${x.columns.join(", ")})`}
                  >
                    {x.name} ({x.columns.join(", ")})
                  </div>
                ))
              ) : (
                <div className="text-sm text-muted-foreground">{t("data.indexes.none")}</div>
              )}
            </InspectorBox>
          </InspectorGroup>
        </>
      )}
      {db && (
        <InspectorGroup title={t("data.file.title")}>
          <KeyValueList>
            <KeyValueRow label={t("data.file.size")} value={<span className="tabular-nums">{bytes(db.size)}</span>} />
            <KeyValueRow
              label={t("data.file.journal")}
              value={db.wal ? t("appsdata.journal.wal") : t("appsdata.journal.rollback")}
            />
            <KeyValueRow
              label={t("data.file.copied")}
              value={
                <span className="tabular-nums">
                  {copiedAt && db.copied ? when(copiedAt, now) : t("appsdata.never")}
                </span>
              }
            />
            {db.copied && (
              <KeyValueRow
                label={t("data.file.userVersion")}
                value={<span className="tabular-nums">{db.userVersion}</span>}
              />
            )}
          </KeyValueList>
          {stack.app.skipped ? (
            <p className="mt-1.5 text-xs text-muted-foreground">
              {t("appsdata.skipped", { count: stack.app.skipped })}
            </p>
          ) : null}
        </InspectorGroup>
      )}
      <InspectorGroup>
        <div className="flex min-w-0 flex-wrap gap-1.5">
          <Button onClick={refresh} disabled={busy || !online}>
            <RefreshCw aria-hidden />
            {busy ? t("appsdata.refreshing") : t("data.file.refresh")}
          </Button>
          <Button onClick={save} disabled={!db?.copied}>
            <Download aria-hidden />
            {t("appsdata.download")}
          </Button>
        </div>
        {!online && <p className="mt-1.5 text-xs text-muted-foreground">{t("appsdata.refreshAsleep")}</p>}
        {error && (
          <p role="alert" className="mt-1.5 text-sm text-danger">
            {error}
          </p>
        )}
      </InspectorGroup>
    </div>
  )
}

function SqlView({ stack, db }: { stack: Stack; db: AppsDataDatabase }) {
  const now = useNow(60_000)
  const [query, setQuery] = useState("")
  const [running, setRunning] = useState(false)
  const [error, setError] = useState<string>()
  const [history, setHistory] = useState<string[]>([])
  const [result, setResult] = useState<{ names: string[]; rows: CellValue[][]; ms: number; truncated: boolean }>()
  const run = (sql: string) => {
    setRunning(true)
    setError(undefined)
    const started = performance.now()
    appsdataQuery({ id: stack.device, package: stack.app.package, db: db.path }, { sql })
      .then((r) => {
        setResult({ names: r.columns, rows: toRows(r.rows), ms: performance.now() - started, truncated: r.truncated })
        setHistory((h) => [sql, ...h.filter((x) => x !== sql)].slice(0, 20))
      })
      .catch((err: unknown) => {
        setResult(undefined)
        setError(errText(err))
      })
      .finally(() => setRunning(false))
  }
  return (
    <div className="grid min-h-0 flex-1 content-start gap-3 overflow-y-auto px-4.5 py-4">
      <SqlConsole
        {...kitProps.sqlConsole}
        query={query}
        onQueryChange={setQuery}
        onRun={run}
        running={running}
        error={error}
        note={t("data.sql.note", { time: when(stack.app.copiedAt ?? 0, now) })}
        history={history}
        onHistorySelect={setQuery}
        maxQueryLength={100_000}
        result={
          result ? { rowCount: result.rows.length, durationMs: result.ms, truncated: result.truncated } : undefined
        }
      />
      {result && (
        <Panel padding="none" className="min-h-60 overflow-hidden">
          <DataGrid
            {...kitProps.dataGrid}
            label={t("data.result.label")}
            columns={refineColumns(resultColumns(result.names, result.rows), result.rows)}
            rows={result.rows}
            total={result.rows.length}
            timeZone={timeZone}
            values="stored"
            empty={t("appsdata.noRows")}
          />
        </Panel>
      )}
    </div>
  )
}

interface WorkspaceProps {
  sidebar: ReactNode
  status: string
  stack: Stack | undefined
  group: Group | undefined
  db: AppsDataDatabase | undefined
  view: View
  onView: (v: View) => void
  onFile: (path: string) => void
  onRefreshed: () => void
  fallback: ReactNode
}

function Workspace({ sidebar, status, stack, group, db, view, onView, onFile, onRefreshed, fallback }: WorkspaceProps) {
  const copiedAt = stack?.app.copiedAt ?? 0
  const ready = Boolean(stack && db?.copied)
  const base = stack && db ? `${stack.key}/${db.path}/${copiedAt}` : ""
  const tables = useQuery(`appsdata-tables:${base}`, () =>
    stack && db && ready
      ? appsdataTables({ id: stack.device, package: stack.app.package, db: db.path })
      : Promise.resolve(undefined),
  )
  const [picked, setPicked] = useState<string>()
  const [offset, setOffset] = useState(0)
  const [cell, setCell] = useState<GridCell>(firstCell)
  const [copiedKey, setCopiedKey] = useState<string>()
  const [widths, setWidths] = useState<Record<string, readonly number[]>>({})
  const list = tables.data ?? []
  const table = list.find((x) => x.name === picked) ?? list[0]
  const rowsQuery = useQuery(`appsdata-rows:${base}/${table?.name ?? ""}/${offset}`, () =>
    stack && db && table
      ? appsdataRows({
          id: stack.device,
          package: stack.app.package,
          db: db.path,
          table: table.name,
          limit: PAGE,
          offset,
        })
      : Promise.resolve(undefined),
  )
  const rows = rowsQuery.data ? toRows(rowsQuery.data.rows) : []
  const columns = table ? refineColumns(columnsOf(table.columns), rows) : []
  const cellKey = `${base}/${table?.name ?? ""}/${cell.row}/${cell.col}`
  const copy = (text: string) => {
    void navigator.clipboard.writeText(text).then(() => setCopiedKey(cellKey))
  }
  const online = group?.device.online ?? false
  const widthKey = `${base}/${table?.name ?? ""}`

  let content: ReactNode
  if (!stack || !db) content = fallback
  else if (!db.copied)
    content = (
      <Empty
        icon={<Database />}
        title={t("appsdata.noCopy.title")}
        description={online ? t("appsdata.noCopy.description") : t("appsdata.noCopy.asleep")}
      />
    )
  else if (view === "sql") content = <SqlView key={base} stack={stack} db={db} />
  else if (tables.error && !tables.data) content = <LoadError {...kitProps.loadError} onRetry={tables.reload} />
  else if (tables.loading && !tables.data)
    content = (
      <DataGrid
        {...kitProps.dataGrid}
        className="min-h-0 flex-1"
        label={t("data.tables.label")}
        columns={[]}
        rows={[]}
        loading
      />
    )
  else if (list.length === 0) content = <Empty icon={<Database />} title={t("appsdata.noTables")} />
  else
    content = (
      <>
        <div className="border-b border-border px-3 py-2.5">
          <TableChips
            {...kitProps.tableChips}
            label={t("data.tables.label")}
            tables={list.map((x) => ({ name: x.name, rowCount: x.rows }))}
            value={table?.name}
            onValueChange={(n) => {
              setPicked(n)
              setOffset(0)
              setCell(firstCell)
            }}
          />
        </div>
        {view === "schema" ? (
          <div className="min-h-0 flex-1 overflow-y-auto px-4.5 py-4">
            <SchemaCards
              {...kitProps.schemaCards}
              tables={list.map((x) => ({
                name: x.name,
                rowCount: x.rows,
                columns: x.columns.map((c) => ({
                  name: c.name,
                  declaredType: c.type,
                  primaryKey: c.pk,
                  notNull: c.notNull,
                })),
                indexes: x.indexes,
              }))}
            />
          </div>
        ) : table ? (
          <DataGrid
            {...kitProps.dataGrid}
            className="min-h-0 flex-1"
            label={t("data.grid.label", { table: table.name })}
            columns={columns}
            rows={rows}
            offset={offset}
            total={table.rows}
            pageSize={PAGE}
            onRangeChange={(r) => setOffset(Math.max(0, Math.floor(r.start / PAGE) * PAGE))}
            activeCell={cell}
            onActiveCellChange={setCell}
            resizable
            columnWidths={widths[widthKey]}
            onColumnWidthsChange={(next) => setWidths((w) => ({ ...w, [widthKey]: next }))}
            resizeLabel={(c) => t("data.column.resize", { column: c.name })}
            onCopyCell={copy}
            copied={copiedKey === cellKey}
            copyLabel={t("data.cell.copyCell")}
            copiedLabel={t("data.cell.copied")}
            timeZone={timeZone}
            values="stored"
            loading={rowsQuery.loading}
            error={rowsQuery.error ? t("app.error") : undefined}
            onRetry={rowsQuery.reload}
            empty={t("appsdata.noRows")}
          />
        ) : null}
      </>
    )

  const labels = fileLabels(stack?.app.databases ?? [])
  return (
    <PageShell
      section="data"
      subtitle={t("data.page.subtitle")}
      status={status}
      inspector={
        stack ? (
          <Inspector
            stack={stack}
            online={online}
            db={db}
            table={view === "data" ? table : undefined}
            columns={columns}
            rows={rows}
            offset={offset}
            cell={cell}
            view={view}
            copied={copiedKey === cellKey}
            onCopy={copy}
            onRefreshed={onRefreshed}
          />
        ) : undefined
      }
      inspectorLabel={t("data.page.inspectorLabel")}
    >
      <div className="flex h-full min-h-0 min-w-0">
        {sidebar}
        <div className="flex min-h-0 min-w-0 flex-1 flex-col">
          {stack && db && (
            <>
              <div className="flex min-h-9.5 min-w-0 flex-wrap items-center gap-2.5 border-b border-border px-3 py-1.5">
                <span aria-hidden className="grid min-w-5 shrink-0 place-items-center [&>svg]:size-4">
                  {iconOf(stack, online)}
                </span>
                <div className="me-1.5 grid min-w-0 flex-1 leading-tight">
                  <b className="truncate font-mono text-sm font-semibold" dir="auto" title={db.path}>
                    {baseName(db.path)}
                  </b>
                  <span
                    className="truncate font-mono text-2xs text-muted-foreground"
                    dir="auto"
                    title={devicePath(stack.app.package, db.path)}
                  >
                    {devicePath(stack.app.package, db.path)}
                  </span>
                </div>
                <SegmentedControl
                  aria-label={t("data.view.label")}
                  value={view}
                  onValueChange={(v) => onView(v === "schema" || v === "sql" ? v : "data")}
                >
                  <SegmentedControlItem value="data">{t("data.view.data")}</SegmentedControlItem>
                  <SegmentedControlItem value="schema">{t("data.view.schema")}</SegmentedControlItem>
                  <SegmentedControlItem value="sql">{t("data.view.sql")}</SegmentedControlItem>
                </SegmentedControl>
              </div>
              {stack.app.databases.length > 1 && (
                <FileTabs
                  label={t("data.files.label")}
                  files={stack.app.databases.map((d) => ({
                    name: labels.get(d.path) ?? d.path,
                    description: bytes(d.size),
                  }))}
                  value={labels.get(db.path)}
                  onValueChange={(name) => onFile([...labels].find(([, l]) => l === name)?.[0] ?? name)}
                />
              )}
            </>
          )}
          {content}
        </div>
      </div>
    </PageShell>
  )
}

export default function AppsDataPage() {
  const location = useLocation()
  const list = useQuery("every-appsdata", () => listEveryAppsData(), 30_000)
  const now = useNow(60_000)
  const [query, setQuery] = useState("")
  const [picked, setPicked] = useState<string>()
  const [file, setFile] = useState<string>()
  const [view, setView] = useState<View>("data")
  const groups = groupsOf(list.data ?? [])
  const stacks = groups.flatMap((g) => g.stacks)
  const wanted = picked ?? targetOf(location)
  const stack = stacks.find((s) => s.key === wanted) ?? stacks[0]
  const group = groups.find((g) => g.device.id === stack?.device)
  const db = stack?.app.databases.find((d) => d.path === file) ?? stack?.app.databases[0]
  const fileCount = stacks.reduce((n, s) => n + s.app.databases.length, 0)

  const fallback =
    list.error && !list.data ? (
      <LoadError {...kitProps.loadError} onRetry={list.reload} />
    ) : (
      <Empty
        icon={<Database />}
        title={list.loading ? t("app.loading") : t("appsdata.empty.title")}
        description={t("appsdata.empty.description")}
      />
    )

  const sidebar = (
    <div className="flex w-75 min-w-0 shrink-0 flex-col border-e border-border bg-background">
      <div className="flex min-h-9.5 min-w-0 items-center border-b border-border px-3 py-1.5">
        <Input
          type="search"
          variant="search"
          aria-label={t("data.filter.label")}
          placeholder={t("data.filter.label")}
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          start={<Search />}
          className="flex-1"
        />
      </div>
      <div className="grid min-h-0 min-w-0 flex-1 content-start gap-6 overflow-y-auto px-4.5 pt-6.5 pb-4">
        {groups.map((g) => {
          const shown = filterStacks(g.stacks, query)
          const files = shown.reduce((n, s) => n + s.app.databases.length, 0)
          let note: string | undefined
          if (!g.device.online)
            note = g.copiedAt ? t("appsdata.asleepNote", { time: when(g.copiedAt, now) }) : t("appsdata.asleepNoCopy")
          else if (g.device.source === "copy") note = t("appsdata.liveError")
          return (
            <section key={g.device.id} aria-label={g.device.name} className="grid min-w-0 gap-2">
              <div className="flex min-w-0 items-center gap-2 text-xs font-semibold text-muted-foreground">
                <StatusDot
                  status={g.status}
                  label={g.device.online ? t("data.group.online") : t("data.group.asleep")}
                />
                <span className="min-w-0 flex-1 truncate" dir="auto" title={g.device.name}>
                  {g.device.name}
                </span>
                <span className="font-medium tabular-nums">{t("data.group.files", { count: files })}</span>
              </div>
              {note && <p className="-mt-0.5 text-xs text-muted-foreground">{note}</p>}
              {shown.length ? (
                <DatabaseStackGrid>
                  {shown.map((s) => (
                    <DatabaseStack
                      {...kitProps.databaseStack}
                      key={s.key}
                      name={appName(s.app)}
                      description={s.app.label ? s.app.package : undefined}
                      icon={iconOf(s, g.device.online)}
                      files={s.app.databases.map((d) => ({ name: baseName(d.path), size: bytes(d.size) }))}
                      selected={stack ? s.key === stack.key : false}
                      onClick={() => {
                        setPicked(s.key)
                        setFile(undefined)
                      }}
                    />
                  ))}
                </DatabaseStackGrid>
              ) : (
                <p className="text-sm text-muted-foreground">{t("data.group.noMatches")}</p>
              )}
            </section>
          )
        })}
      </div>
    </div>
  )

  return (
    <Workspace
      key={stack && db ? `${stack.key}/${db.path}` : "none"}
      sidebar={sidebar}
      status={t("data.page.status", { count: stacks.length, databases: fileCount })}
      stack={stack}
      group={group}
      db={db}
      view={view}
      onView={setView}
      onFile={setFile}
      onRefreshed={list.reload}
      fallback={fallback}
    />
  )
}
