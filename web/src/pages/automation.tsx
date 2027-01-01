import {
  Button,
  DataTable,
  DiffView,
  InspectorGroup,
  LoadError,
  RunTimeline,
  Sheet,
  SheetContent,
  Tag,
  type DataTableColumn,
} from "@popcan/ui"
import { TriangleAlert, Wrench } from "lucide-react"
import { useState } from "react"
import {
  repairsList,
  repairsReport,
  runsRepair,
  tracesGet,
  type SkillRun,
  type SkillWeek,
  type TraceRecord,
} from "../api/api.gen"
import { keepDiffMode, readDiffMode } from "../cards/diff-mode"
import { t, type MessageKey } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { Counted } from "../lib/counted"
import { useQuery } from "../lib/use-query"
import { healthOf, patchLines, traceSteps } from "./automation-model"
import { skillError } from "./skills-model"

const PAGE = 500
const MAX_PAGES = 4

async function allRecords(work: string): Promise<TraceRecord[]> {
  const out: TraceRecord[] = []
  let after = 0
  for (let i = 0; i < MAX_PAGES; i++) {
    const page = await tracesGet({ work, after, limit: PAGE })
    out.push(...page)
    const last = page.at(-1)
    if (page.length < PAGE || !last) break
    after = last.id
  }
  return out
}

export function RunTraceSheet({ run, work, onClose }: { run: SkillRun; work: string; onClose: () => void }) {
  const live = run.status === "running" || run.status === "queued"
  const q = useQuery(`run-trace:${run.id}:${run.status}`, () => allRecords(work), live ? 3000 : 0)
  const steps = q.data ? traceSteps(q.data, run) : []
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent
        {...kitProps.sheetContent}
        title={t("skillsp.trace.title")}
        description={t("skillsp.trace.description", { id: run.id })}
      >
        {q.error && !q.data ? (
          <LoadError {...kitProps.loadError} title={t("skillsp.trace.failed")} onRetry={q.reload} />
        ) : (
          <RunTimeline
            {...kitProps.runTimeline}
            steps={steps}
            maxSteps={300}
            emptyText={q.loading && !q.data ? t("app.loading") : t("skillsp.trace.empty")}
          />
        )}
      </SheetContent>
    </Sheet>
  )
}

export function RepairButton({ run, onStarted }: { run: SkillRun; onStarted: () => void }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  if (run.status !== "failed" || !run.failure) return null
  return (
    <>
      {error && (
        <span role="alert" className="min-w-0 truncate text-xs text-danger" title={error}>
          {error}
        </span>
      )}
      <Button
        size="sm"
        variant="ghost"
        loading={busy}
        onClick={() => {
          setBusy(true)
          setError(undefined)
          runsRepair({ id: run.id })
            .then(onStarted)
            .catch((err: unknown) => setError(skillError(err)))
            .finally(() => setBusy(false))
        }}
      >
        <Wrench aria-hidden />
        {t("skillsp.repair.start")}
      </Button>
    </>
  )
}

type Count = Exclude<keyof SkillWeek, "week" | "skill">

const counts: readonly [Count, MessageKey][] = [
  ["runs", "skillsp.report.column.runs"],
  ["breaks", "skillsp.report.column.breaks"],
  ["inFront", "skillsp.report.column.inFront"],
  ["repairs", "skillsp.report.column.repairs"],
  ["held", "skillsp.report.column.held"],
  ["cameBack", "skillsp.report.column.cameBack"],
  ["tokensPerRepair", "skillsp.report.column.tokens"],
]

const reportColumns = (): DataTableColumn<SkillWeek>[] => [
  {
    id: "week",
    header: t("skillsp.report.column.week"),
    cell: (row) => <span className="tabular-nums whitespace-nowrap">{row.week}</span>,
  },
  { id: "skill", header: t("skillsp.report.column.skill"), mono: true, cell: (row) => row.skill },
  ...counts.map(([id, header]): DataTableColumn<SkillWeek> => ({
    id,
    header: t(header),
    align: "end",
    cell: (row) => (
      <span className="tabular-nums">
        <Counted of={row[id]} />
      </span>
    ),
  })),
]

export function ReportTable({ rows, loading }: { rows: readonly SkillWeek[]; loading?: boolean }) {
  return (
    <DataTable<SkillWeek>
      {...kitProps.dataTable}
      label={t("skillsp.report.title")}
      columns={reportColumns()}
      rows={rows}
      getRowId={(row) => `${row.week}/${row.skill}`}
      density="compact"
      layout="table"
      loading={loading}
      empty={t("skillsp.report.empty")}
    />
  )
}

function ReportSheet({ onClose }: { onClose: () => void }) {
  const q = useQuery("repairs-report", () => repairsReport())
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent
        {...kitProps.sheetContent}
        title={t("skillsp.report.title")}
        description={t("skillsp.report.description")}
      >
        {q.error && !q.data ? (
          <LoadError {...kitProps.loadError} title={t("skillsp.report.failed")} onRetry={q.reload} />
        ) : (
          <ReportTable rows={q.data ?? []} loading={q.loading && !q.data} />
        )}
      </SheetContent>
    </Sheet>
  )
}

export function SkillHealth({ slug, runs }: { slug: string; runs: readonly SkillRun[] }) {
  const repairs = useQuery(`skill-repairs:${slug}`, () => repairsList({ skill: slug }), 10_000)
  const h = healthOf(runs, repairs.data ?? [])
  const [report, setReport] = useState(false)
  return (
    <InspectorGroup title={t("skillsp.repair.title")}>
      <div className="grid min-w-0 gap-1.5 text-sm">
        {repairs.error && !repairs.data && <LoadError {...kitProps.loadError} onRetry={repairs.reload} />}
        {h.failing.length === 0 && repairs.data && !h.repair && (
          <p className="text-muted-foreground">{t("skillsp.repair.healthy")}</p>
        )}
        {h.failing.map((fn) => (
          <p key={fn} className="flex min-w-0 items-center gap-1.5 text-danger">
            <TriangleAlert aria-hidden className="size-3.5 shrink-0" />
            <span className="min-w-0 truncate">{t("skillsp.repair.lastFailed", { fn })}</span>
          </p>
        ))}
        {h.repair && (
          <p className="flex min-w-0 flex-wrap items-center gap-1.5">
            <Tag tone={h.repair.status === "fixed" ? "ok" : h.repair.status === "unfixed" ? "warn" : undefined}>
              {t("skillsp.repair.status", { status: h.repair.status })}
            </Tag>
            <span className="min-w-0 truncate font-mono text-2xs text-muted-foreground">{h.repair.ref}</span>
          </p>
        )}
        <Button size="sm" variant="ghost" className="justify-self-start" onClick={() => setReport(true)}>
          {t("skillsp.report.open")}
        </Button>
        {report && <ReportSheet onClose={() => setReport(false)} />}
      </div>
    </InspectorGroup>
  )
}

export function PatchView({ patch }: { patch: string }) {
  return (
    <DiffView
      {...kitProps.diffView}
      label={t("inbox.changes")}
      lines={patchLines(patch)}
      wrap
      maxHeight="lg"
      words
      defaultMode={readDiffMode()}
      onModeChange={(mode) => keepDiffMode(mode)}
    />
  )
}

export function FailingNote({ names }: { names: string | undefined }) {
  if (!names) return null
  return (
    <p className="mt-1 flex min-w-0 items-center gap-1.5 text-xs text-danger">
      <TriangleAlert aria-hidden className="size-3.5 shrink-0" />
      <span className="min-w-0 truncate" dir="auto" title={names}>
        {t("home.widget.failing", { names })}
      </span>
    </p>
  )
}
