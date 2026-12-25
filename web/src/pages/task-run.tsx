import {
  Button,
  Empty,
  KeyValueList,
  KeyValueRow,
  LoadError,
  RunTimeline,
  SectionHeading,
  TaskStatusPill,
  TextButton,
  formatRunDuration,
  type PageAction,
} from "@popcan/ui"
import { Eye, ListChecks, RefreshCw, Square } from "lucide-react"
import { useState, type ReactNode } from "react"
import { runsCancel, runsGet, tasksList, tasksRun, tasksZone, type SkillRun, type Task } from "../api/api.gen"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { errorText } from "../lib/act"
import { when } from "../lib/format"
import { Dock } from "../lib/page-parts"
import { navigate } from "../lib/router"
import { useNarrow } from "../lib/use-narrow"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { skillPath } from "./home-model"
import { runPath } from "./addresses"
import { browserOffset, byHand, hookLabel, runOfSkill, taskPath, took } from "./tasks-model"

const GOES_ON = new Set(["queued", "running", "waiting"])

function Block({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="grid min-w-0 content-start gap-1.5">
      <SectionHeading title={title} />
      {children}
    </section>
  )
}

function Output({ children }: { children: string }) {
  return (
    <pre
      dir="auto"
      className="max-h-96 min-w-0 overflow-auto rounded-lg bg-hover px-3 py-2.5 font-mono text-xs leading-relaxed whitespace-pre-wrap [overflow-wrap:anywhere] select-text"
    >
      {children}
    </pre>
  )
}

export function RunDetails({
  run,
  task,
  now,
  offsetMinutes,
}: {
  run: SkillRun
  task: Task | undefined
  now: number
  offsetMinutes: number
}) {
  const view = runOfSkill(run)
  const skill = skillPath(run.skill)
  return (
    <>
      <KeyValueList>
        <KeyValueRow
          label={t("tasks.run.function")}
          value={skill ? <TextButton onClick={() => navigate(skill)}>{run.ref}</TextButton> : run.ref}
        />
        {task && (
          <KeyValueRow
            label={t("tasks.run.openTask")}
            value={<TextButton onClick={() => navigate(taskPath(task.id))}>{task.name}</TextButton>}
          />
        )}
        <KeyValueRow
          label={t("tasks.run.startedBy")}
          value={
            <bdi>
              {[run.caller, run.event ? hookLabel(run.event) : ""].filter(Boolean).join(" · ") || run.callerKind}
            </bdi>
          }
        />
        <KeyValueRow label={t("tasks.runs.column.started")} value={when(view.startedAt, now)} />
        <KeyValueRow label={t("tasks.runs.column.took")} value={formatRunDuration(took(view, now))} />
      </KeyValueList>
      {run.error && (
        <p role="status" className="text-sm text-danger" dir="auto">
          {run.error}
        </p>
      )}
      {run.continuedAs && (
        <div className="flex min-w-0 flex-wrap items-center gap-2 text-sm text-muted-foreground">
          <p className="min-w-0">{t("tasks.run.continued")}</p>
          <TextButton onClick={() => navigate(runPath(run.continuedAs ?? ""))}>{t("tasks.run.openNext")}</TextButton>
        </div>
      )}
      {view.steps.length > 0 && (
        <Block title={t("tasks.run.steps")}>
          <RunTimeline {...kitProps.runTimeline} steps={view.steps} offsetMinutes={offsetMinutes} />
        </Block>
      )}
      {run.result !== undefined && run.result !== null && (
        <Block title={t("tasks.run.result")}>
          <Output>{JSON.stringify(run.result, null, 2)}</Output>
        </Block>
      )}
      {run.logs.length > 0 && (
        <Block title={t("tasks.run.log")}>
          <Output>{run.logs.map((l) => l.text).join("\n")}</Output>
        </Block>
      )}
    </>
  )
}

/** One run of a skill's function. */
export function RunPage({ id }: { id: string }) {
  const [error, setError] = useState<string>()
  const [over, setOver] = useState(false)
  const narrow = useNarrow()
  const now = useNow(over ? 60_000 : 1000)
  const q = useQuery(`run:${id}`, () => runsGet({ id }), over ? 0 : 2000)
  const tasks = useQuery("tasks", () => tasksList(), 15_000)
  const zone = useQuery("tasks-zone", () => tasksZone(), 300_000)
  const run = q.data
  const ended = run !== undefined && !GOES_ON.has(run.status)
  if (ended !== over) setOver(ended)
  const task = tasks.data?.find((x) => x.id === run?.taskId)
  const missing = q.error instanceof ApiError && q.error.status === 404
  const act = (p: Promise<unknown>, then: () => void) => {
    setError(undefined)
    p.then(then).catch((err: unknown) => setError(errorText(err)))
  }
  const actions: PageAction[] = []
  if (run?.status === "running")
    actions.push({
      id: "watch",
      label: t("shell.run.watch"),
      icon: <Eye aria-hidden />,
      onSelect: () => navigate(`/phone?display=${run.display}`),
    })
  if (run && !ended)
    actions.push({
      id: "stop",
      label: t("common.action.stop"),
      icon: <Square aria-hidden />,
      variant: "danger-ghost",
      onSelect: () => act(runsCancel({ id }), q.reload),
    })
  const again =
    ended && task && byHand(task) ? (
      <Button
        variant={narrow ? "neutral" : "secondary"}
        onClick={() => act(tasksRun({ id: task.id }), () => navigate(taskPath(task.id)))}
      >
        <RefreshCw aria-hidden />
        {t("tasks.run.runAgain")}
      </Button>
    ) : undefined
  return (
    <PageShell
      section="tasks"
      pageKey={`run:${id}`}
      unnamed={!run || (run.taskId !== undefined && !tasks.data && !tasks.error)}
      title={run ? (task?.name ?? run.ref) : t("tasks.page.inspectorLabel")}
      onBack={() => navigate(taskPath(task?.id))}
      backLabel={task ? t("tasks.run.back") : t("tasks.page.back")}
      actions={again && !narrow ? again : actions}
    >
      <div className="flex h-full min-h-0 flex-col overflow-y-auto">
        <div className="mx-auto grid w-full max-w-225 min-w-0 shrink-0 grow content-start gap-4.5 px-4 py-5">
          {error && (
            <p role="alert" className="text-sm text-danger">
              {error}
            </p>
          )}
          {run ? (
            <>
              <div className="flex min-w-0 flex-wrap items-center gap-2">
                <TaskStatusPill {...kitProps.taskStatusPill} status={runOfSkill(run).status} />
                <span className="min-w-0 truncate font-mono text-xs text-muted-foreground">{run.id}</span>
              </div>
              <RunDetails run={run} task={task} now={now} offsetMinutes={zone.data?.offsetMinutes ?? browserOffset} />
            </>
          ) : missing ? (
            <Empty
              icon={<ListChecks aria-hidden />}
              title={t("tasks.run.missing.title")}
              description={t("tasks.run.missing.description")}
            />
          ) : q.error ? (
            <LoadError {...kitProps.loadError} onRetry={q.reload} />
          ) : (
            <p className="text-sm text-muted-foreground">{t("app.loading")}</p>
          )}
        </div>
        {again && <Dock>{again}</Dock>}
      </div>
    </PageShell>
  )
}
