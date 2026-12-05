import {
  Button,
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
  Meter,
  SchemaCards,
  SegmentedControl,
  SegmentedControlItem,
  SqlConsole,
  SwitchRow,
  TableChips,
} from "@popcan/ui"
import { Code, Database, Search, Sparkles, Trash2 } from "lucide-react"
import { useState, type ReactNode } from "react"
import {
  agentdataOwners,
  agentdataPolicy,
  agentdataPolicySet,
  agentdataQuery,
  agentdataReset,
  agentdataRows,
  agentdataTables,
  tasksList,
  type OwnerInfo,
  type Policy,
} from "../api/api.gen"
import { t } from "../i18n"
import { bytes } from "../lib/format"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { columnsOf, filterOwners, ownerKey, ownerName, resultColumns, toRows, type Group } from "./agentdata-model"
import { kitProps } from "../i18n/kit.gen"

type View = "data" | "schema" | "sql"

const MAX_OWNER_BYTES = 64 << 20
const PAGE = 100
const GROUPS: readonly { kind: Group; label: string }[] = [
  { kind: "task", label: "agent.data.group.tasks" },
  { kind: "skill", label: "agent.data.group.skills" },
  { kind: "agent", label: "agent.data.group.memory" },
]
const tones: Record<Group, string> = {
  task: "bg-agent-soft text-agent",
  skill: "bg-warn-soft text-warn",
  agent: "bg-primary-soft text-primary",
}
const describe: Record<Group, string> = {
  task: "agent.data.owner.scriptTask",
  skill: "agent.data.owner.skill",
  agent: "agent.data.owner.memory",
}

function OwnerIcon({ kind }: { kind: Group }) {
  const Icon = kind === "skill" ? Code : Sparkles
  return (
    <span className={`squircle-strong grid size-5 place-items-center rounded-sm-plus ${tones[kind]}`}>
      <Icon className="size-3.5" />
    </span>
  )
}

const errText = (err: unknown) => (err instanceof Error && err.message ? err.message : t("app.error"))

function PolicyBox({ owner }: { owner: OwnerInfo }) {
  const key = ownerKey(owner)
  const q = useQuery(`agentdata-policy:${key}`, () => agentdataPolicy(owner.owner))
  const [error, setError] = useState<string>()
  const set = (patch: Partial<Policy>) => {
    if (!q.data) return
    setError(undefined)
    agentdataPolicySet(owner.owner, { ...q.data, ...patch })
      .then(q.reload)
      .catch((err: unknown) => setError(errText(err)))
  }
  const p = q.data
  return (
    <InspectorBox>
      <SwitchRow
        label={t("agent.data.access.ownerWrites")}
        checked={p?.ownerWrites ?? false}
        disabled={!p}
        onCheckedChange={(v) => set({ ownerWrites: v })}
      />
      <SwitchRow
        label={t("agent.data.access.ownerSchema")}
        checked={p?.ownerSchema ?? false}
        disabled={!p}
        onCheckedChange={(v) => set({ ownerSchema: v })}
      />
      <SwitchRow
        label={t("agent.data.access.otherAgents")}
        checked={p?.othersRead ?? false}
        disabled={!p}
        onCheckedChange={(v) => set({ othersRead: v })}
      />
      <div className="flex min-w-0 items-center justify-between gap-2.5 text-sm text-muted-foreground">
        <span className="min-w-0 truncate">{t("agent.data.access.mcp")}</span>
        <span className="shrink-0">{t("agent.data.access.mcpValue")}</span>
      </div>
      {(error || q.error) && (
        <p role="alert" className="text-sm text-danger">
          {error ?? t("app.error")}
        </p>
      )}
    </InspectorBox>
  )
}

function Inspector({ owner, name, onReset }: { owner: OwnerInfo; name: string; onReset: () => void }) {
  const [confirm, setConfirm] = useState(false)
  const [error, setError] = useState<string>()
  const used = owner.size
  return (
    <div className="grid min-w-0 content-start">
      <InspectorGroup>
        <KeyValueList>
          <KeyValueRow label={t("agent.data.file.owner")} value={<span dir="auto">{name}</span>} />
          <KeyValueRow label={t("agentdata.kind")} value={t(describe[owner.owner.kind])} />
        </KeyValueList>
      </InspectorGroup>
      <InspectorGroup title={t("agent.data.limits.title")}>
        <InspectorBox>
          <div className="grid min-w-0 gap-1.5">
            <div className="flex min-w-0 justify-between gap-2 text-xs">
              <span className="min-w-0 truncate tabular-nums">
                {t("agentdata.used", { size: bytes(used), files: owner.files.length })}
              </span>
              <span className="shrink-0 text-muted-foreground">
                {t("agentdata.cap", { size: bytes(MAX_OWNER_BYTES) })}
              </span>
            </div>
            <Meter
              value={used}
              max={MAX_OWNER_BYTES}
              label={t("agent.data.limits.meter")}
              valueText={`${bytes(used)} / ${bytes(MAX_OWNER_BYTES)}`}
              thresholds={{ warn: 0.75, danger: 0.95 }}
            />
          </div>
        </InspectorBox>
      </InspectorGroup>
      <InspectorGroup title={t("agent.data.access.title")}>
        <PolicyBox key={ownerKey(owner)} owner={owner} />
      </InspectorGroup>
      <InspectorGroup>
        <div className="grid min-w-0 gap-1.5">
          <Button
            variant="danger-ghost"
            onClick={() => {
              if (!confirm) {
                setConfirm(true)
                return
              }
              agentdataReset(owner.owner)
                .then(onReset)
                .catch((err: unknown) => setError(errText(err)))
            }}
          >
            <Trash2 aria-hidden />
            <span className="truncate">{confirm ? t("agentdata.resetConfirm") : t("agent.data.actions.reset")}</span>
          </Button>
          {confirm && <p className="text-xs text-muted-foreground">{t("agentdata.resetHint")}</p>}
          {error && (
            <p role="alert" className="text-sm text-danger">
              {error}
            </p>
          )}
        </div>
      </InspectorGroup>
    </div>
  )
}

function SqlView({ owner, file }: { owner: OwnerInfo; file: string }) {
  const [query, setQuery] = useState("")
  const [running, setRunning] = useState(false)
  const [error, setError] = useState<string>()
  const [result, setResult] = useState<{
    names: string[]
    rows: ReturnType<typeof toRows>
    ms: number
    truncated: boolean
  }>()
  const [history, setHistory] = useState<string[]>([])
  const run = (sql: string) => {
    setRunning(true)
    setError(undefined)
    const started = performance.now()
    agentdataQuery({ ...owner.owner, file }, { sql })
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
        note={t("agentdata.sqlNote")}
        history={history}
        onHistorySelect={setQuery}
        maxQueryLength={100_000}
        result={
          result ? { rowCount: result.rows.length, durationMs: result.ms, truncated: result.truncated } : undefined
        }
      />
      {result && (
        <div className="squircle min-h-60 min-w-0 overflow-hidden rounded-xl border border-border bg-surface">
          <DataGrid
            {...kitProps.dataGrid}
            label={t("agentdata.result")}
            columns={resultColumns(result.names, result.rows)}
            rows={result.rows}
            total={result.rows.length}
            empty={t("agentdata.noRows")}
          />
        </div>
      )}
    </div>
  )
}

function Browser({ owner, file, view }: { owner: OwnerInfo; file: string; view: View }) {
  const key = `${ownerKey(owner)}/${file}`
  const tables = useQuery(`agentdata-tables:${key}`, () => agentdataTables({ ...owner.owner, file }))
  const [picked, setPicked] = useState<string>()
  const [offset, setOffset] = useState(0)
  const list = tables.data ?? []
  const table = list.find((x) => x.name === picked) ?? list[0]
  const rows = useQuery(`agentdata-rows:${key}/${table?.name ?? ""}/${offset}`, () =>
    table
      ? agentdataRows({ ...owner.owner, file, table: table.name, limit: PAGE, offset })
      : Promise.resolve(undefined),
  )
  if (view === "sql") return <SqlView key={key} owner={owner} file={file} />
  if (tables.error && !tables.data) return <LoadError {...kitProps.loadError} onRetry={tables.reload} />
  if (list.length === 0)
    return <Empty icon={<Database />} title={tables.loading ? t("app.loading") : t("agentdata.noTables")} />
  return (
    <>
      <div className="border-b border-border px-3 py-2.5">
        <TableChips
          {...kitProps.tableChips}
          label={t("agentdata.tables")}
          tables={list.map((x) => ({ name: x.name, rowCount: x.rows }))}
          value={table?.name}
          onValueChange={(n) => {
            setPicked(n)
            setOffset(0)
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
          label={t("agentdata.rows", { table: table.name })}
          columns={columnsOf(table.columns)}
          rows={rows.data ? toRows(rows.data.rows) : []}
          offset={offset}
          total={table.rows}
          pageSize={PAGE}
          onRangeChange={(r) => setOffset(Math.max(0, Math.floor(r.start / PAGE) * PAGE))}
          loading={rows.loading}
          error={rows.error ? t("app.error") : undefined}
          onRetry={rows.reload}
          empty={t("agentdata.noRows")}
        />
      ) : null}
    </>
  )
}

export default function AgentDataPage() {
  const owners = useQuery("agentdata-owners", () => agentdataOwners(), 30_000)
  const tasks = useQuery("tasks", () => tasksList())
  const [query, setQuery] = useState("")
  const [selected, setSelected] = useState<string>()
  const [file, setFile] = useState<string>()
  const [view, setView] = useState<View>("data")
  const all = owners.data ?? []
  const owner = all.find((o) => ownerKey(o) === selected) ?? all[0]
  const fileName = owner?.files.find((f) => f.name === file)?.name ?? owner?.files[0]?.name
  const shown = filterOwners(all, query, tasks.data)
  const fileCount = all.reduce((n, o) => n + o.files.length, 0)
  const name = owner ? ownerName(owner, tasks.data) : ""
  let main: ReactNode
  if (owners.error && !owners.data) main = <LoadError {...kitProps.loadError} onRetry={owners.reload} />
  else if (!owner || !fileName)
    main = (
      <Empty
        icon={<Database />}
        title={owners.loading ? t("app.loading") : t("agentdata.empty.title")}
        description={t("agentdata.empty.description")}
      />
    )
  else
    main = (
      <>
        <div className="flex min-h-9.5 min-w-0 flex-wrap items-center gap-2.5 border-b border-border px-3 py-1.5">
          <span aria-hidden className="grid min-w-5 shrink-0 place-items-center">
            <OwnerIcon kind={owner.owner.kind} />
          </span>
          <div className="me-1.5 grid min-w-0 flex-1 leading-tight">
            <b className="truncate font-mono text-sm font-semibold" title={fileName}>
              {fileName}
            </b>
            <span className="truncate text-2xs text-muted-foreground" dir="auto" title={name}>
              {name}
            </span>
          </div>
          <SegmentedControl
            aria-label={t("agentdata.view")}
            value={view}
            onValueChange={(v) => setView(v === "schema" || v === "sql" ? v : "data")}
          >
            <SegmentedControlItem value="data">{t("agentdata.view.data")}</SegmentedControlItem>
            <SegmentedControlItem value="schema">{t("agentdata.view.schema")}</SegmentedControlItem>
            <SegmentedControlItem value="sql">{t("agentdata.view.sql")}</SegmentedControlItem>
          </SegmentedControl>
        </div>
        {owner.files.length > 1 && (
          <FileTabs
            label={t("agentdata.files")}
            files={owner.files.map((f) => ({ name: f.name, description: bytes(f.size) }))}
            value={fileName}
            onValueChange={setFile}
          />
        )}
        <Browser key={`${ownerKey(owner)}/${fileName}`} owner={owner} file={fileName} view={view} />
      </>
    )
  return (
    <PageShell
      section="agentdata"
      subtitle={t("agent.data.subtitle")}
      status={t("agent.data.status", { count: all.length, databases: fileCount })}
      inspector={
        owner ? (
          <Inspector
            key={ownerKey(owner)}
            owner={owner}
            name={name}
            onReset={() => {
              setSelected(undefined)
              owners.reload()
            }}
          />
        ) : undefined
      }
      inspectorLabel={t("agent.data.access.title")}
    >
      <div className="flex h-full min-h-0 min-w-0">
        <div className="flex w-75 min-w-0 shrink-0 flex-col border-e border-border bg-background">
          <div className="flex min-h-9.5 min-w-0 items-center border-b border-border px-3 py-1.5">
            <Input
              type="search"
              variant="search"
              aria-label={t("agent.data.filter.label")}
              placeholder={t("agent.data.filter.label")}
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              start={<Search />}
              className="flex-1"
            />
          </div>
          <div className="grid min-h-0 min-w-0 flex-1 content-start gap-6 overflow-y-auto px-4.5 pt-6.5 pb-4">
            {GROUPS.map((g) => {
              const items = shown.filter((o) => o.owner.kind === g.kind)
              if (items.length === 0) return null
              return (
                <section key={g.kind} aria-label={t(g.label)} className="grid min-w-0 gap-2">
                  <div className="flex min-w-0 items-center gap-2 text-xs font-semibold text-muted-foreground">
                    <span className="min-w-0 flex-1 truncate">{t(g.label)}</span>
                    <span className="font-medium tabular-nums">
                      {t("agentdata.fileCount", { count: items.reduce((n, o) => n + o.files.length, 0) })}
                    </span>
                  </div>
                  <DatabaseStackGrid>
                    {items.map((o) => (
                      <DatabaseStack
                        {...kitProps.databaseStack}
                        key={ownerKey(o)}
                        name={ownerName(o, tasks.data)}
                        description={t(describe[o.owner.kind])}
                        icon={<OwnerIcon kind={o.owner.kind} />}
                        files={o.files.map((f) => ({ name: f.name, size: bytes(f.size) }))}
                        selected={owner ? ownerKey(o) === ownerKey(owner) : false}
                        onClick={() => {
                          setSelected(ownerKey(o))
                          setFile(undefined)
                        }}
                      />
                    ))}
                  </DatabaseStackGrid>
                </section>
              )
            })}
          </div>
        </div>
        <div className="flex min-h-0 min-w-0 flex-1 flex-col">{main}</div>
      </div>
    </PageShell>
  )
}
