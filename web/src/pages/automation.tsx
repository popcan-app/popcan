import {
  Button,
  DiffView,
  InspectorGroup,
  LoadError,
  RunTimeline,
  SettingsGroup,
  SettingsRow,
  Sheet,
  SheetContent,
  Tag,
} from "@popcan/ui"
import { TriangleAlert, Wrench } from "lucide-react"
import { useState } from "react"
import { repairsList, runsRepair, tracesGet, worksList, type SkillRun, type TraceRecord } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { useQuery } from "../lib/use-query"
import { healthOf, holdersOf, patchLines, traceSteps } from "./automation-model"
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

export function SkillHealth({ slug, runs }: { slug: string; runs: readonly SkillRun[] }) {
  const repairs = useQuery(`skill-repairs:${slug}`, () => repairsList({ skill: slug }), 10_000)
  const h = healthOf(runs, repairs.data ?? [])
  return (
    <InspectorGroup title={t("skillsp.repair.title")}>
      <div className="grid min-w-0 gap-1.5 text-sm">
        {h.failing.length === 0 && !h.repair && <p className="text-muted-foreground">{t("skillsp.repair.healthy")}</p>}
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
      </div>
    </InspectorGroup>
  )
}

export function AppHolders({ device, pkg }: { device: string; pkg: string }) {
  const q = useQuery("works", () => worksList(), 5000)
  const list = holdersOf(q.data, device, pkg)
  return (
    <SettingsGroup title={t("apps.holders.title")}>
      {list.length === 0 ? (
        <SettingsRow label={t("apps.holders.none")} />
      ) : (
        list.map((h) => (
          <SettingsRow
            key={h.id}
            label={<bdi>{h.label || t("apps.holders.kind", { kind: h.kind })}</bdi>}
            description={t("apps.holders.kind", { kind: h.kind })}
          >
            <Tag tone={h.state === "using" ? "ok" : h.state === "paused" ? "warn" : undefined}>
              {h.state === "waiting"
                ? t("apps.holders.waiting", { position: h.position ?? 0 })
                : h.state === "paused"
                  ? t("apps.holders.paused")
                  : t("apps.holders.using")}
            </Tag>
          </SettingsRow>
        ))
      )}
    </SettingsGroup>
  )
}

export function PatchView({ patch }: { patch: string }) {
  return <DiffView {...kitProps.diffView} label={t("inbox.changes")} lines={patchLines(patch)} wrap maxHeight="lg" />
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
