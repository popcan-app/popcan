import {
  Button,
  DataDropTarget,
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
  Meter,
  PhoneLayout,
  SchemaCards,
  SegmentedControl,
  SegmentedControlItem,
  SqlConsole,
  SwitchRow,
  TableChips,
  UploadDialog,
  databaseAccept,
  type DropZoneItem,
  type Rejection,
} from "@popcan/ui"
import { Archive, Code, Database, DatabaseZap, Download, Search, Sparkles, Trash2 } from "lucide-react"
import { useRef, useState, type ReactNode } from "react"
import {
  agentdataExec,
  agentdataOwners,
  agentdataPolicy,
  agentdataPolicySet,
  agentdataQuery,
  agentdataReset,
  agentdataRows,
  agentdataSnapshot,
  agentdataTables,
  tasksList,
  type FileInfo,
  type OwnerInfo,
  type Policy,
} from "../api/api.gen"
import { ApiError } from "../api/request"
import { type MessageKey, t } from "../i18n"
import { errorText } from "../lib/act"
import { bytes, dateTime } from "../lib/format"
import { held, useHeld } from "../lib/held"
import { RowGrid } from "../lib/row-grid"
import { useNarrow } from "../lib/use-narrow"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import {
  columnsOf,
  filterOwners,
  isDatabaseName,
  MAX_UPLOAD_BYTES,
  needsApproval,
  ownerKey,
  ownerName,
  resultColumns,
  toApprove,
  toRows,
  type Group,
} from "./agentdata-model"
import { downloadDatabase, uploadDatabase } from "./agentdata-upload"
import { kitProps } from "../i18n/kit.gen"

type View = "data" | "schema" | "sql"

const MAX_OWNER_BYTES = 64 << 20
const PAGE = 100
const heldQueries = held<Readonly<Record<string, string>>>({}, () => false)
const GROUPS: readonly { kind: Group; label: MessageKey }[] = [
  { kind: "task", label: "agent.data.group.tasks" },
  { kind: "skill", label: "agent.data.group.skills" },
  { kind: "agent", label: "agent.data.group.memory" },
  { kind: "page", label: "agentdata.group.pages" },
  { kind: "upload", label: "agentdata.group.uploads" },
]
const tones: Record<Group, string> = {
  task: "bg-agent-soft text-agent",
  skill: "bg-warn-soft text-warn",
  agent: "bg-primary-soft text-primary",
  page: "bg-warn-soft text-warn",
  upload: "bg-ok-soft text-ok",
}
const describe: Record<Group, MessageKey> = {
  task: "agent.data.owner.scriptTask",
  skill: "agent.data.owner.skill",
  agent: "agent.data.owner.memory",
  page: "agentdata.owner.page",
  upload: "agentdata.owner.upload",
}

function OwnerIcon({ kind }: { kind: Group }) {
  const Icon = kind === "skill" ? Code : kind === "upload" ? Database : Sparkles
  return (
    <span className={`squircle-strong grid size-5 place-items-center rounded-sm-plus ${tones[kind]}`}>
      <Icon className="size-3.5" />
    </span>
  )
}

const uploadsName = () => t("agentdata.group.uploads")

function uploadError(name: string, err: unknown): string {
  if (err instanceof ApiError && err.status === 422) return t("agent.data.import.dropRejected", { name })
  if (err instanceof ApiError && err.status === 403) return t("agentdata.import.refused", { name })
  if (err instanceof ApiError && err.status === 413)
    return t("agentdata.import.full", { name, files: 16, size: bytes(MAX_UPLOAD_BYTES) })
  return t("agentdata.import.failed", { name })
}

function PolicyBox({ owner }: { owner: OwnerInfo }) {
  const key = ownerKey(owner)
  const q = useQuery(`agentdata-policy:${key}`, () => agentdataPolicy(owner.owner))
  const [error, setError] = useState<string>()
  const set = (patch: Partial<Policy>) => {
    if (!q.data) return
    setError(undefined)
    agentdataPolicySet(owner.owner, { ...q.data, ...patch })
      .then(q.reload)
      .catch((err: unknown) => setError(errorText(err)))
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

function Inspector({
  owner,
  name,
  file,
  onReset,
  onSnapshot,
}: {
  owner: OwnerInfo
  name: string
  file: FileInfo | undefined
  onReset: () => void
  onSnapshot: (file: FileInfo) => void
}) {
  const [confirm, setConfirm] = useState(false)
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const [note, setNote] = useState<string>()
  const used = owner.size
  return (
    <div className="grid min-w-0 content-start">
      <InspectorGroup>
        <KeyValueList>
          <KeyValueRow label={t("agent.data.file.owner")} value={<span dir="auto">{name}</span>} />
          <KeyValueRow label={t("agentdata.kind")} value={t(describe[owner.owner.kind])} />
          {file && (
            <KeyValueRow
              label={t("agent.data.file.lastWrite")}
              value={file.modTime ? dateTime(file.modTime) : t("agentdata.never")}
            />
          )}
          {file && <KeyValueRow label={t("agent.data.file.schemaVersion")} value={String(file.schemaVersion)} />}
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
          <div className="flex min-w-0 flex-wrap gap-1.5">
            <Button
              disabled={!file}
              onClick={() => {
                if (file) downloadDatabase(owner.owner.kind, owner.owner.id, file.name)
              }}
            >
              <Download aria-hidden />
              {t("agent.data.actions.export")}
            </Button>
            <Button
              disabled={!file || busy}
              onClick={() => {
                if (!file) return
                setBusy(true)
                setError(undefined)
                setNote(undefined)
                agentdataSnapshot({ ...owner.owner, file: file.name })
                  .then((f) => {
                    setNote(t("agentdata.snapshot.done", { name: f.name }))
                    onSnapshot(f)
                  })
                  .catch((err: unknown) => setError(errorText(err)))
                  .finally(() => setBusy(false))
              }}
            >
              <Archive aria-hidden />
              {t("agent.data.actions.snapshot")}
            </Button>
          </div>
          {note && (
            <p role="status" className="text-xs text-muted-foreground">
              {note}
            </p>
          )}
          <Button
            variant="danger-ghost"
            onClick={() => {
              if (!confirm) {
                setConfirm(true)
                return
              }
              agentdataReset(owner.owner)
                .then(onReset)
                .catch((err: unknown) => setError(errorText(err)))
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

function SqlView({ owner, file, onChanged }: { owner: OwnerInfo; file: string; onChanged: () => void }) {
  const key = `${ownerKey(owner)}/${file}`
  const query = useHeld(heldQueries)[key] ?? ""
  const [running, setRunning] = useState(false)
  const [error, setError] = useState<string>()
  const [result, setResult] = useState<{
    names: string[]
    rows: ReturnType<typeof toRows>
    ms: number
    truncated: boolean
  }>()
  const [history, setHistory] = useState<string[]>([])
  const [refused, setRefused] = useState<string>()
  const pending = toApprove(refused, query)
  const [changed, setChanged] = useState<number>()
  const edit = (sql: string) => {
    heldQueries.change((all) => ({ ...all, [key]: sql }))
    setRefused(undefined)
  }
  const remember = (sql: string) => setHistory((h) => [sql, ...h.filter((x) => x !== sql)].slice(0, 20))
  const run = (sql: string) => {
    setRunning(true)
    setError(undefined)
    setRefused(undefined)
    setChanged(undefined)
    const started = performance.now()
    agentdataQuery({ ...owner.owner, file }, { sql })
      .then((r) => {
        setResult({ names: r.columns, rows: toRows(r.rows), ms: performance.now() - started, truncated: r.truncated })
        remember(sql)
      })
      .catch((err: unknown) => {
        setResult(undefined)
        if (needsApproval(err instanceof ApiError ? err.status : undefined)) setRefused(sql)
        else setError(errorText(err))
      })
      .finally(() => setRunning(false))
  }
  const approve = () => {
    if (!pending || running) return
    const sql = pending
    setRunning(true)
    setRefused(undefined)
    agentdataExec({ ...owner.owner, file }, { sql })
      .then((r) => {
        setChanged(r.rowsAffected)
        remember(sql)
        onChanged()
      })
      .catch((err: unknown) => setError(errorText(err)))
      .finally(() => setRunning(false))
  }
  return (
    <div className="grid min-h-0 flex-1 content-start gap-3 overflow-y-auto px-4.5 py-4">
      <SqlConsole
        {...kitProps.sqlConsole}
        query={query}
        onQueryChange={edit}
        onRun={run}
        running={running}
        error={error}
        note={t("agent.data.sql.note")}
        history={history}
        onHistorySelect={edit}
        maxQueryLength={100_000}
        result={
          result ? { rowCount: result.rows.length, durationMs: result.ms, truncated: result.truncated } : undefined
        }
      />
      {pending !== undefined && (
        <div
          role="alert"
          className="squircle flex min-w-0 flex-wrap items-center gap-2.5 rounded-lg bg-warn-soft px-3 py-2 text-sm"
        >
          <span className="min-w-0 flex-1">{t("agentdata.approve.text")}</span>
          <pre
            dir="ltr"
            className="order-last max-h-60 w-full min-w-0 overflow-auto font-mono text-xs whitespace-pre-wrap [overflow-wrap:anywhere]"
          >
            {pending}
          </pre>
          <Button variant="primary" onClick={approve}>
            {t("agentdata.approve.run")}
          </Button>
        </div>
      )}
      {changed !== undefined && (
        <p role="status" className="text-sm text-muted-foreground">
          {t("agentdata.approve.done", { count: changed })}
        </p>
      )}
      {result && (
        <div className="squircle min-h-60 min-w-0 overflow-hidden rounded-xl border border-border bg-surface">
          <RowGrid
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

function Browser({
  owner,
  file,
  view,
  onChanged,
}: {
  owner: OwnerInfo
  file: string
  view: View
  onChanged: () => void
}) {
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
  if (view === "sql")
    return (
      <SqlView
        key={key}
        owner={owner}
        file={file}
        onChanged={() => {
          tables.reload()
          onChanged()
        }}
      />
    )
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
        <RowGrid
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
  const narrow = useNarrow()
  const owners = useQuery("agentdata-owners", () => agentdataOwners(), 30_000)
  const tasks = useQuery("tasks", () => tasksList())
  const [query, setQuery] = useState("")
  const [selected, setSelected] = useState<string>()
  const [file, setFile] = useState<string>()
  const [view, setView] = useState<View>("data")
  const [uploads, setUploads] = useState<DropZoneItem[]>([])
  const [importOpen, setImportOpen] = useState(false)
  const [dropError, setDropError] = useState<string>()
  const running = useRef(new Map<string, () => void>())
  const all = owners.data ?? []
  const owner = all.find((o) => ownerKey(o) === selected) ?? all[0]
  const fileName = owner?.files.find((f) => f.name === file)?.name ?? owner?.files[0]?.name
  const shown = filterOwners(all, query, tasks.data)
  const fileCount = all.reduce((n, o) => n + o.files.length, 0)
  const name = owner ? ownerName(owner, tasks.data, uploadsName()) : ""
  const fileInfo = owner?.files.find((f) => f.name === fileName)
  const patch = (id: string, next: Partial<DropZoneItem>) =>
    setUploads((list) => list.map((it) => (it.id === id ? { ...it, ...next } : it)))
  const upload = (accepted: File[], rejected: Rejection<File>[]) => {
    const refused = rejected[0]?.file ?? accepted.find((f) => !isDatabaseName(f.name))
    const files = accepted.filter((f) => isDatabaseName(f.name)).slice(0, 1)
    setDropError(
      refused && files.length === 0
        ? isDatabaseName(refused.name)
          ? t("agentdata.import.full", { name: refused.name, files: 16, size: bytes(MAX_UPLOAD_BYTES) })
          : t("agent.data.import.dropRejected", { name: refused.name })
        : undefined,
    )
    const first = files[0]
    if (!first) return
    const id = `${first.name}:${first.size}:${first.lastModified}`
    setUploads([{ id, name: first.name, size: first.size, status: "uploading", progress: 0 }])
    setImportOpen(true)
    const job = uploadDatabase(first, (progress) => patch(id, { progress }))
    running.current.set(id, job.abort)
    job.done
      .then((f) => {
        patch(id, { status: "done", progress: 1 })
        setSelected("upload/owner")
        setFile(f.name)
        owners.reload()
      })
      .catch((err: unknown) => {
        const message = uploadError(first.name, err)
        patch(id, { status: "error", progress: null, error: message })
      })
      .finally(() => running.current.delete(id))
  }
  const cancelUploads = () => {
    for (const abort of running.current.values()) abort()
    running.current.clear()
    setUploads([])
  }
  const importButton = (
    <UploadDialog
      {...kitProps.uploadDialog}
      open={importOpen}
      onOpenChange={setImportOpen}
      trigger={
        <Button>
          <DatabaseZap aria-hidden />
          {t("agent.data.import.button")}
        </Button>
      }
      destination={t("agent.data.import.destination")}
      accept={databaseAccept}
      maxFiles={1}
      maxSize={MAX_UPLOAD_BYTES}
      items={uploads}
      labels={{ ...kitProps.uploadDialog.labels, title: t("agent.data.import.dialogTitle") }}
      onUpload={upload}
      onCancel={cancelUploads}
      onDone={() => setUploads([])}
    />
  )
  let main: ReactNode
  if (owners.error && !owners.data) main = <LoadError {...kitProps.loadError} onRetry={owners.reload} />
  else if (!owner || !fileName)
    main = (
      <Empty
        icon={<Database />}
        title={owners.loading ? t("app.loading") : t("agentdata.empty.title")}
        description={t("agentdata.empty.description")}
        action={importButton}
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
          {importButton}
          <SegmentedControl
            aria-label={t("agentdata.view.label")}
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
        <Browser
          key={`${ownerKey(owner)}/${fileName}`}
          owner={owner}
          file={fileName}
          view={view}
          onChanged={owners.reload}
        />
      </>
    )
  return (
    <PageShell
      section="agentdata"
      inspector={
        owner ? (
          <Inspector
            key={ownerKey(owner)}
            owner={owner}
            name={name}
            file={fileInfo}
            onSnapshot={(f) => {
              setFile(f.name)
              owners.reload()
            }}
            onReset={() => {
              setSelected(undefined)
              owners.reload()
            }}
          />
        ) : undefined
      }
      inspectorLabel={t("agent.data.access.title")}
      inside={
        selected && owner
          ? {
              id: ownerKey(owner),
              title: name,
              onBack: () => setSelected(undefined),
              backLabel: t("agentdata.back"),
            }
          : undefined
      }
    >
      <PhoneLayout
        {...kitProps.phoneLayout}
        view={selected || (!owner && !owners.loading) ? "detail" : "list"}
        onBack={() => setSelected(undefined)}
        detailHeader={owner !== undefined && !narrow}
        listWidth="min(18.75rem,40%)"
        listLabel={t("agent.data.filter.label")}
        detailLabel={name || t("agentdata.empty.title")}
        list={
          <div className="flex h-full min-h-0 min-w-0 flex-col">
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
            <div className="grid min-h-0 min-w-0 flex-1 content-start gap-6 overflow-y-auto px-4.5 pt-4.5 pb-4">
              {owners.data && (
                <p className="text-xs text-muted-foreground">
                  {t("agent.data.status", { count: all.length, databases: fileCount })}
                </p>
              )}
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
                          name={ownerName(o, tasks.data, uploadsName())}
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
        }
        detail={
          <DataDropTarget
            {...kitProps.dataDropTarget}
            className="flex h-full min-h-0 min-w-0 flex-col"
            title={t("agent.data.import.dropTitle")}
            description={t("agent.data.import.dropDescription")}
            maxSize={MAX_UPLOAD_BYTES}
            error={dropError}
            onDismissError={() => setDropError(undefined)}
            onFiles={upload}
          >
            {main}
          </DataDropTarget>
        }
      />
    </PageShell>
  )
}
