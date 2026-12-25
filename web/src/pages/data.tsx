import {
  AppIcon,
  Button,
  cellCopyText,
  CopyButton,
  DatabaseStack,
  DatabaseStackGrid,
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
  PhoneLayout,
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
import { Database, Download, KeyRound, Search } from "lucide-react"
import { useState, type ReactNode } from "react"
import {
  appsdataList,
  appsdataQuery,
  appsdataRows,
  appsdataTables,
  type AppsDataDatabase,
  type Table,
} from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { copy, errorText } from "../lib/act"
import { download } from "../lib/download"
import { bytes } from "../lib/format"
import { held, useHeld } from "../lib/held"
import { useLocation } from "../lib/router"
import { RowGrid } from "../lib/row-grid"
import { useNarrow } from "../lib/use-narrow"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { columnsOf, resultColumns, toRows } from "./agentdata-model"
import {
  appName,
  baseName,
  devicePath,
  downloadUrl,
  fileLabels,
  filterStacks,
  phoneStatus,
  refineColumns,
  stacksOf,
  targetOf,
  userOf,
  type Stack,
} from "./data-model"

type View = "data" | "schema" | "sql"

const PAGE = 100
const heldQueries = held<Readonly<Record<string, string>>>({}, () => false)
const firstCell: GridCell = { row: 0, col: 0 }
const timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone
const formatTime = makeTimeFormatter(timeZone)

function iconOf(stack: Stack, online: boolean, size: "sm" | "md" = "sm") {
  const src = online ? `/api/v1/device/apps/${encodeURIComponent(stack.app.package)}/icon` : undefined
  return <AppIcon name={appName(stack.app)} src={src} size={size} />
}

function profileLabel(user: number, name?: string): string {
  if (user === 0) return t("data.profile.main")
  return name ? `${name} (${user})` : t("data.profile.item", { id: user })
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
}

function Inspector({ stack, online, db, table, columns, rows, offset, cell, view, copied, onCopy }: InspectorProps) {
  const [error, setError] = useState<string>()
  const column = view === "data" ? columns[cell.col] : undefined
  const value = column ? rows[cell.row - offset]?.[cell.col] : undefined
  const text = column ? cellCopyText(value ?? null, column, formatTime, "stored") : null
  const save = () => {
    if (!db) return
    setError(undefined)
    download(downloadUrl(stack.app.package, db.path, stack.user > 0 ? stack.user : undefined), baseName(db.path)).catch(
      (err: unknown) => setError(errorText(err)),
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
          </KeyValueList>
        </InspectorGroup>
      )}
      <InspectorGroup>
        <div className="flex min-w-0 flex-wrap gap-1.5">
          <Button onClick={save} disabled={!db || !online}>
            <Download aria-hidden />
            {t("appsdata.download")}
          </Button>
        </div>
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
  const key = `${stack.key}/${db.path}`
  const query = useHeld(heldQueries)[key] ?? ""
  const setQuery = (sql: string) => heldQueries.change((all) => ({ ...all, [key]: sql }))
  const [running, setRunning] = useState(false)
  const [error, setError] = useState<string>()
  const [history, setHistory] = useState<string[]>([])
  const [result, setResult] = useState<{ names: string[]; rows: CellValue[][]; ms: number; truncated: boolean }>()
  const userParam = stack.user > 0 ? { user: stack.user } : {}
  const run = (sql: string) => {
    setRunning(true)
    setError(undefined)
    const started = performance.now()
    appsdataQuery({ package: stack.app.package, db: db.path, ...userParam }, { sql })
      .then((r) => {
        setResult({ names: r.columns, rows: toRows(r.rows), ms: performance.now() - started, truncated: r.truncated })
        setHistory((h) => [sql, ...h.filter((x) => x !== sql)].slice(0, 20))
      })
      .catch((err: unknown) => {
        setResult(undefined)
        setError(errorText(err))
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
        note={t("data.sql.note")}
        history={history}
        onHistorySelect={setQuery}
        maxQueryLength={100_000}
        result={
          result ? { rowCount: result.rows.length, durationMs: result.ms, truncated: result.truncated } : undefined
        }
      />
      {result && (
        <Panel padding="none" className="min-h-60 overflow-hidden">
          <RowGrid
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
  named: boolean
  onBack: () => void
  tabs: ReactNode
  online: boolean
  stack: Stack | undefined
  db: AppsDataDatabase | undefined
  view: View
  onView: (v: View) => void
  onFile: (path: string) => void
  fallback: ReactNode
}

function Workspace({
  sidebar,
  named,
  onBack,
  tabs,
  online,
  stack,
  db,
  view,
  onView,
  onFile,
  fallback,
}: WorkspaceProps) {
  const narrow = useNarrow()
  const userParam = stack && stack.user > 0 ? { user: stack.user } : {}
  const base = stack && db ? `${stack.key}/${db.path}` : ""
  const tables = useQuery(`appsdata-tables:${base}:${online}`, () =>
    stack && db && online
      ? appsdataTables({ package: stack.app.package, db: db.path, ...userParam })
      : Promise.resolve(undefined),
  )
  const [picked, setPicked] = useState<string>()
  const [offset, setOffset] = useState(0)
  const [cell, setCell] = useState<GridCell>(firstCell)
  const [copiedKey, setCopiedKey] = useState<string>()
  const [widths, setWidths] = useState<Record<string, readonly number[]>>({})
  const [at, setAt] = useState(base)
  if (at !== base) {
    setAt(base)
    setPicked(undefined)
    setOffset(0)
    setCell(firstCell)
  }
  const list = tables.data ?? []
  const table = list.find((x) => x.name === picked) ?? list[0]
  const rowsQuery = useQuery(`appsdata-rows:${base}/${table?.name ?? ""}/${offset}:${online}`, () =>
    stack && db && table && online
      ? appsdataRows({
          package: stack.app.package,
          db: db.path,
          table: table.name,
          limit: PAGE,
          offset,
          ...userParam,
        })
      : Promise.resolve(undefined),
  )
  const rows = rowsQuery.data ? toRows(rowsQuery.data.rows) : []
  const columns = table ? refineColumns(columnsOf(table.columns), rows) : []
  const cellKey = `${base}/${table?.name ?? ""}/${cell.row}/${cell.col}`
  const copyCell = (text: string) => {
    copy(text, () => setCopiedKey(cellKey))
  }
  const widthKey = `${base}/${table?.name ?? ""}`

  let content: ReactNode
  if (!stack || !db || !online) content = fallback
  else if (view === "sql") content = <SqlView key={base} stack={stack} db={db} />
  else if (tables.error && !tables.data) content = <LoadError {...kitProps.loadError} onRetry={tables.reload} />
  else if (tables.loading && !tables.data)
    content = (
      <RowGrid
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
          <RowGrid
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
            onCopyCell={copyCell}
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
      tabs={tabs}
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
            onCopy={copyCell}
          />
        ) : undefined
      }
      inspectorLabel={t("data.page.inspectorLabel")}
      inside={
        named && stack ? { id: stack.key, title: appName(stack.app), onBack, backLabel: t("appsdata.back") } : undefined
      }
    >
      <PhoneLayout
        {...kitProps.phoneLayout}
        view={named ? "detail" : "list"}
        onBack={onBack}
        detailHeader={stack !== undefined && !narrow}
        listWidth="min(18.75rem,40%)"
        listLabel={t("data.filter.label")}
        detailLabel={stack ? appName(stack.app) : t("appsdata.empty.title")}
        list={sidebar}
        detail={
          <div className="flex h-full min-h-0 min-w-0 flex-col">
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
                      title={devicePath(stack.app.package, db.path, stack.user)}
                    >
                      {devicePath(stack.app.package, db.path, stack.user)}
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
        }
      />
    </PageShell>
  )
}

export default function AppsDataPage() {
  const location = useLocation()
  const [pickedUser, setPickedUser] = useState<number>()
  const user = pickedUser ?? userOf(location)
  const list = useQuery(`appsdata:${user}`, () => appsdataList(user > 0 ? { user } : {}), 30_000)
  const [query, setQuery] = useState("")
  const [picked, setPicked] = useState<string | null>()
  const [file, setFile] = useState<string>()
  const [view, setView] = useState<View>("data")

  const phone = list.data
  const online = phone?.online ?? false
  const stacks = stacksOf(phone)
  const wanted = picked === undefined ? targetOf(location) : picked
  const stack = stacks.find((s) => s.key === wanted) ?? stacks[0]
  const db = stack?.app.databases.find((d) => d.path === file) ?? stack?.app.databases[0]
  const fileCount = stacks.reduce((n, s) => n + s.app.databases.length, 0)
  const shown = filterStacks(stacks, query)
  const shownFiles = shown.reduce((n, s) => n + s.app.databases.length, 0)
  const secondaryProfiles = (phone?.profiles ?? [])
    .filter((p) => p.user > 0 && p.user <= 999)
    .toSorted((a, b) => a.user - b.user)

  const tabs =
    secondaryProfiles.length > 0 || user > 0 ? (
      <SegmentedControl
        aria-label={t("data.profile.label")}
        value={String(user)}
        onValueChange={(v) => {
          const next = /^\d{1,3}$/.test(v) ? Number(v) : 0
          setPickedUser(next)
          setPicked(undefined)
          setFile(undefined)
        }}
      >
        <SegmentedControlItem value="0">{t("data.profile.main")}</SegmentedControlItem>
        {secondaryProfiles.map((p) => (
          <SegmentedControlItem key={p.user} value={String(p.user)}>
            <bdi>{profileLabel(p.user, p.name)}</bdi>
          </SegmentedControlItem>
        ))}
      </SegmentedControl>
    ) : undefined

  const fallback =
    list.error && !list.data ? (
      <LoadError {...kitProps.loadError} onRetry={list.reload} />
    ) : (
      <Empty
        icon={<Database />}
        title={list.loading ? t("app.loading") : t("appsdata.empty.title")}
        description={!online && phone ? t("appsdata.asleepNote") : t("appsdata.empty.description")}
      />
    )

  const note = phone && !online ? t("appsdata.asleepNote") : phone?.error ? t("appsdata.liveError") : undefined
  const sidebar = (
    <div className="flex h-full min-h-0 min-w-0 flex-col">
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
      <div className="grid min-h-0 min-w-0 flex-1 content-start gap-2 overflow-y-auto px-4.5 pt-4.5 pb-4">
        <div className="flex min-w-0 items-center gap-2 text-xs font-semibold text-muted-foreground">
          <StatusDot status={phoneStatus(phone)} label={online ? t("data.group.online") : t("data.group.asleep")} />
          <span className="min-w-0 flex-1 truncate">{online ? t("data.group.online") : t("data.group.asleep")}</span>
          <span className="font-medium tabular-nums">{t("data.group.files", { count: shownFiles })}</span>
        </div>
        {phone && (
          <p className="text-xs text-muted-foreground">
            {t("data.page.status", { count: stacks.length, databases: fileCount })}
          </p>
        )}
        {note && <p className="text-xs text-muted-foreground">{note}</p>}
        {shown.length ? (
          <DatabaseStackGrid>
            {shown.map((s) => (
              <DatabaseStack
                {...kitProps.databaseStack}
                key={s.key}
                name={appName(s.app)}
                description={s.app.label ? s.app.package : undefined}
                icon={iconOf(s, online)}
                files={s.app.databases.map((d) => ({ name: baseName(d.path), size: bytes(d.size) }))}
                selected={stack ? s.key === stack.key : false}
                onClick={() => {
                  setPicked(s.key)
                  setFile(undefined)
                }}
              />
            ))}
          </DatabaseStackGrid>
        ) : stacks.length > 0 ? (
          <p className="text-sm text-muted-foreground">{t("data.group.noMatches")}</p>
        ) : null}
      </div>
    </div>
  )

  return (
    <Workspace
      sidebar={sidebar}
      named={Boolean(wanted) || (!stack && !list.loading)}
      onBack={() => setPicked(null)}
      tabs={tabs}
      online={online}
      stack={stack}
      db={db}
      view={view}
      onView={setView}
      onFile={setFile}
      fallback={fallback}
    />
  )
}
