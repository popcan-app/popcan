import {
  Button,
  Empty,
  KeyValueList,
  KeyValueRow,
  LoadError,
  Meter,
  RunStrip,
  Switch,
  Tag,
  TaskKindTag,
  TaskStatusPill,
  cn,
  formatRunDuration,
  type MoreMenuItem,
} from "@popcan/ui"
import { Bot, ListChecks, Play, Smartphone, Square, Trash2 } from "lucide-react"
import { useState } from "react"
import {
  agentChatCancel,
  agentChats,
  devicesProfilesList,
  runsCancel,
  runsList,
  sendLimits,
  settingsList,
  skillsList,
  tasksDelete,
  tasksEnable,
  tasksList,
  tasksRun,
  tasksZone,
  usageGet,
  type DeviceAndroidProfile,
  type Filter as HookFilter,
  type SendUsage,
  type Task,
} from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { errorText as errText } from "../lib/act"
import { Counted } from "../lib/counted"
import { exactCount, when } from "../lib/format"
import { DeleteQuestion, Dock, H2, Line, Lines } from "../lib/page-parts"
import { navigate } from "../lib/router"
import { useNarrow } from "../lib/use-narrow"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import type { RouteProps } from "../routes"
import { PageShell } from "../shell/page-shell"
import { chatPath, runPath } from "./addresses"
import { settingMap } from "./agent-model"
import { skillPath } from "./home-model"
import { stepsLabel } from "./settings/agent-policy-model"
import { LimitNote } from "./settings/send-limits"
import { usePhoneApps } from "./stash/apps"
import { partTitle, TaskEditor, type TaskPart } from "./task-edit"
import { RunPage } from "./task-run"
import { TasksOverview } from "./tasks-list"
import {
  approvedRefs,
  browserOffset,
  budgetOf,
  byHand,
  describeHook,
  describeStart,
  hookLabel,
  madeBy,
  profileLabel,
  readRecent,
  RECENT_PART,
  runOfChat,
  runOfSkill,
  runRoute,
  sourceOf,
  statusNote,
  taskPath,
  taskRoute,
  taskStatus,
  took,
  zoneLabel,
  type RunView,
  type TaskBudget,
} from "./tasks-model"
import { valuesText } from "./task-values-model"
import { ChatTokens } from "./chat-tokens"
import { money } from "./usage-model"

function BudgetRow({ budget }: { budget: TaskBudget }) {
  const text = (n: (count: number) => string) =>
    t("tasks.budget.tokens", { used: n(budget.tokensToday), max: n(budget.dailyBudget) })
  return (
    <div className="grid min-w-0 gap-1.5 border-t border-border p-2.5 text-sm">
      <div className="flex min-w-0 justify-between gap-2.5">
        <span className="min-w-0 truncate">{t("tasks.budget.today")}</span>
        <span className="min-w-0 truncate tabular-nums">
          <Counted of={text} />
        </span>
      </div>
      <Meter
        label={t("tasks.budget.today")}
        value={Math.min(budget.tokensToday, budget.dailyBudget)}
        max={budget.dailyBudget}
        valueText={text(exactCount)}
        tone="agent"
      />
    </div>
  )
}

function SkillHook({ task, slug, hook }: { task: Task; slug: string; hook?: HookFilter }) {
  const apps = usePhoneApps()
  return (
    <div className="grid min-w-0 gap-3">
      <KeyValueList>
        <KeyValueRow label={t("tasks.script.title")} value={task.ref ?? ""} />
        <KeyValueRow label={t("tasks.when.title")} value={hook ? describeHook(hook, apps.nameOf) : ""} />
      </KeyValueList>
      <p className="min-w-0 text-sm text-muted-foreground">{t("tasks.edit.skillNote", { slug })}</p>
    </div>
  )
}

const GOES_ON = new Set<string>(["queued", "running", "waiting"])

function RunLine({ run, kind, now, onOpen }: { run: RunView; kind: Task["kind"]; now: number; onOpen: () => void }) {
  const spent = (run.input ?? 0) + (run.output ?? 0)
  return (
    <Line
      title={when(run.startedAt, now)}
      text={
        <span className={cn(run.status === "failed" && "text-danger")}>
          {[
            run.error || kitProps.taskStatusPill.statusLabels[run.status],
            formatRunDuration(took(run, now)),
            run.event && hookLabel(run.event),
          ]
            .filter(Boolean)
            .join(" · ")}
        </span>
      }
      end={
        kind === "agent" && spent > 0 ? (
          <span className="text-muted-foreground">
            <ChatTokens input={run.input ?? 0} cached={run.cached} output={run.output ?? 0} />
          </span>
        ) : undefined
      }
      onOpen={onOpen}
    />
  )
}

function TaskWaiting({ waiting }: { waiting: SendUsage["waiting"] }) {
  const first = waiting[0]
  if (!first) return null
  return (
    <div className="mb-3 grid min-w-0 justify-items-start gap-2">
      <LimitNote limit={first.limit} />
      <Button size="sm" variant="primary" onClick={() => navigate(`/inbox/${encodeURIComponent(first.item)}`)}>
        {t("tasks.send.openRequest")}
      </Button>
      {waiting.length > 1 && (
        <p className="text-sm text-muted-foreground">{t("tasks.send.waiting", { count: waiting.length })}</p>
      )}
    </div>
  )
}

function TaskPage({ id }: { id: string }) {
  const now = useNow(15_000)
  const narrow = useNarrow()
  const [part, setPart] = useState<TaskPart>()
  const [deleting, setDeleting] = useState(false)
  const [actionError, setActionError] = useState<string>()
  const list = useQuery("tasks", () => tasksList(), 15_000)
  const skills = useQuery("skills", () => skillsList())
  const apps = usePhoneApps()
  const zoneQuery = useQuery("tasks-zone", () => tasksZone(), 300_000)
  const usage = useQuery("tasks-usage", () => usageGet({ days: 1 }), 60_000)
  const settings = useQuery("tasks-settings", () => settingsList(), 60_000)
  const profiles = useQuery(
    "tasks-profiles",
    () => devicesProfilesList().catch(() => [] as DeviceAndroidProfile[]),
    60_000,
  )
  const profileList = profiles.data ?? []
  const zone = {
    offsetMinutes: zoneQuery.data?.offsetMinutes ?? browserOffset,
    label: zoneLabel(zoneQuery.data),
  }
  const refs = approvedRefs(skills.data)
  const task = list.data?.find((x) => x.id === id)
  const runs = useQuery(
    `task-runs:${task?.id ?? ""}:${task?.kind ?? ""}`,
    async (): Promise<RunView[]> => {
      if (!task) return []
      if (task.kind === "script") return (await runsList({ task: task.id, limit: 30 })).map(runOfSkill)
      return (await agentChats({ limit: 200 }))
        .filter((c) => c.source === "task" && c.taskId === task.id)
        .slice(0, 30)
        .map(runOfChat)
    },
    5000,
  )
  const send = useQuery(
    `task-send:${task?.id ?? ""}`,
    async () => (task ? sendLimits({ task: task.id }) : undefined),
    10_000,
  )
  const runList = runs.data ?? []
  const last = runList[0]

  const act = (p: Promise<unknown>) => {
    setActionError(undefined)
    p.then(() => {
      list.reload()
      runs.reload()
    }).catch((err: unknown) => setActionError(errText(err)))
  }

  const fromSkill = task && sourceOf(task)?.kind === "skill" ? sourceOf(task)?.slug : undefined
  const note = task && statusNote(task.lastStatus)
  const resting = task?.restUntil !== undefined && task.restUntil * 1000 > now ? task.restUntil : undefined

  const stop = (run: RunView) =>
    act(task?.kind === "script" ? runsCancel({ id: run.id }) : agentChatCancel({ id: run.id }))
  const openRun = (run: RunView) => navigate(task?.kind === "agent" ? chatPath(run.id) : runPath(run.id))
  const goes = last && GOES_ON.has(last.status) ? last : undefined
  const chats = task?.kind === "agent" && goes !== undefined
  const recent = useQuery(
    `task-waits:${chats}`,
    () => (chats ? readRecent("chat", RECENT_PART) : Promise.resolve(undefined)),
    chats ? 5000 : 0,
  )
  const asks = chats && recent.data?.items.some((i) => i.id === goes.id && i.state === "waiting") === true
  const main = asks ? (
    <Button variant="neutral" onClick={() => openRun(goes)}>
      {t("tasks.detail.answer")}
    </Button>
  ) : goes ? (
    <Button onClick={() => stop(goes)}>
      <Square aria-hidden />
      {t("common.action.stop")}
    </Button>
  ) : task && byHand(task) ? (
    <Button variant="neutral" onClick={() => act(tasksRun({ id: task.id }))}>
      <Play aria-hidden />
      {last?.status === "failed" ? t("tasks.run.runAgain") : t("tasks.detail.runNow")}
    </Button>
  ) : undefined
  const menu: MoreMenuItem[] = []
  if (asks)
    menu.push({
      id: "stop",
      label: t("common.action.stop"),
      icon: <Square aria-hidden />,
      onSelect: () => stop(goes),
    })
  if (task && !fromSkill)
    menu.push({
      id: "delete",
      label: t("common.action.delete"),
      icon: <Trash2 aria-hidden />,
      tone: "danger",
      separated: menu.length > 0,
      onSelect: () => setDeleting(true),
    })
  const skill = task?.kind === "script" ? skillPath((task.ref ?? "").split("#")[0] ?? "") : undefined
  const file = task && sourceOf(task)
  const budget = task?.kind === "agent" ? budgetOf(usage.data, task.id) : undefined
  const risky = task?.kind === "agent" && settings.data ? stepsLabel(settingMap(settings.data)) : undefined

  return (
    <PageShell
      section="tasks"
      pageKey={`task:${id}`}
      unnamed={!task}
      title={task?.name ?? t("tasks.page.title")}
      onBack={() => navigate(taskPath(undefined))}
      backLabel={t("tasks.page.back")}
      actions={narrow ? undefined : main}
      menu={menu}
    >
      <div className="flex h-full min-h-0 flex-col overflow-y-auto">
        <div className="mx-auto grid w-full max-w-160 min-w-0 shrink-0 grow content-start gap-8 px-4 pt-5 pb-14 md:px-8 md:pt-9">
          {task ? (
            <>
              <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                <TaskKindTag kind={task.kind} />
                {taskStatus(task.lastStatus) && (
                  <TaskStatusPill {...kitProps.taskStatusPill} status={taskStatus(task.lastStatus)!} />
                )}
                {note ? <Tag>{note}</Tag> : null}
                {resting ? <Tag>{t("tasks.detail.resting", { time: when(resting, now) })}</Tag> : null}
                {fromSkill ? (
                  <Tag>
                    <span className="min-w-0 truncate">{t("tasks.detail.fromSkill", { slug: fromSkill })}</span>
                  </Tag>
                ) : null}
                {task.agent ? (
                  <Tag>
                    <Bot aria-hidden />
                    <span className="min-w-0 truncate">{t("tasks.detail.madeBy", { name: madeBy(task) ?? "" })}</span>
                  </Tag>
                ) : null}
                {task.profile > 0 ? (
                  <Tag>
                    <Smartphone aria-hidden />
                    <span className="min-w-0 truncate">{profileLabel(task.profile, profileList)}</span>
                  </Tag>
                ) : null}
              </div>
              {actionError && (
                <p role="alert" className="text-sm text-danger">
                  {actionError}
                </p>
              )}
              <TaskWaiting waiting={send.data?.waiting ?? []} />
              {!fromSkill && (
                <section className="grid min-w-0 gap-2">
                  <H2
                    end={
                      <Button variant="ghost" onClick={() => setPart("what")}>
                        {t("common.action.edit")}
                      </Button>
                    }
                  >
                    {partTitle("what", task.kind)}
                  </H2>
                  {task.kind === "agent" ? (
                    <p dir="auto" className="text-base text-pretty whitespace-pre-wrap [overflow-wrap:anywhere]">
                      {task.prompt}
                    </p>
                  ) : (
                    <>
                      <p dir="ltr" className="font-mono text-sm [overflow-wrap:anywhere]">
                        {task.ref}
                      </p>
                      <p className="text-sm text-muted-foreground">{t("tasks.script.noModel")}</p>
                    </>
                  )}
                </section>
              )}
              {fromSkill && <SkillHook task={task} slug={fromSkill} hook={task.hook} />}
              <section className="min-w-0">
                <H2>{t("tasks.detail.settings")}</H2>
                <Lines className="mt-1">
                  <li>
                    <label className="flex min-h-14 items-center justify-between gap-3 text-sm font-medium">
                      {t("tasks.detail.enabled")}
                      <Switch
                        aria-label={t("tasks.detail.enabled")}
                        checked={task.enabled}
                        onCheckedChange={(on) => act(tasksEnable({ id: task.id }, { enabled: on }))}
                      />
                    </label>
                  </li>
                  {!fromSkill && (
                    <Line
                      title={t("tasks.when.title")}
                      text={task.nextAt ? t("tasks.detail.next", { time: when(task.nextAt, now) }) : undefined}
                      end={<span className="text-muted-foreground">{describeStart(task, apps.nameOf)}</span>}
                      onOpen={() => setPart("when")}
                    />
                  )}
                  {skill && (
                    <Line
                      title={t("tasks.script.skill")}
                      end={<span className="text-muted-foreground">{task.ref?.split("#")[0]}</span>}
                      onOpen={() => navigate(skill)}
                    />
                  )}
                  {!fromSkill && (
                    <>
                      <Line title={t("tasks.send.title")} onOpen={() => setPart("limits")} />
                      <Line
                        title={t("tasks.detail.more")}
                        text={[
                          task.kind === "agent" &&
                            (task.model === "fast" ? t("tasks.agent.modelFast") : t("tasks.agent.modelAgent")),
                          `${t("tasks.edit.profile")}: ${profileLabel(task.profile, profileList)}`,
                          task.leaveOpen && t("tasks.edit.leaveOpen"),
                          task.kind === "script" && valuesText(task.params),
                        ]
                          .filter(Boolean)
                          .join(" · ")}
                        onOpen={() => setPart("more")}
                      />
                    </>
                  )}
                </Lines>
                {task.kind === "agent" && (
                  <KeyValueList className="mt-4">
                    <KeyValueRow label={t("tasks.agent.agent")} value={t("tasks.agent.builtIn")} />
                    {risky !== undefined && <KeyValueRow label={t("tasks.agent.risky")} value={t(risky)} />}
                    {budget && (
                      <KeyValueRow
                        label={t("tasks.budget.task")}
                        value={
                          <Counted
                            of={(n) =>
                              t("tasks.budget.taskValue", {
                                cost: money(budget.taskCost),
                                tokens: n(budget.taskTokens),
                              })
                            }
                          />
                        }
                      />
                    )}
                    {budget && budget.dailyBudget > 0 && <BudgetRow budget={budget} />}
                  </KeyValueList>
                )}
                {file?.kind === "file" && (
                  <p className="mt-3 min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">
                    {t("tasks.edit.fileNote", { path: `tasks/${file.slug}/TASK.md` })}
                  </p>
                )}
              </section>
              <section className="grid min-w-0 gap-3">
                <H2>{t("tasks.runs.title")}</H2>
                {runList.length > 0 ? (
                  <>
                    <RunStrip
                      {...kitProps.runStrip}
                      label={t("tasks.runs.last", { count: runList.length })}
                      runs={runList.toReversed().map((r, i) => ({
                        id: r.id,
                        status: r.status,
                        label: t("tasks.runs.item", { number: i + 1 }),
                      }))}
                      onSelect={(run) => {
                        const found = runList.find((r) => r.id === run)
                        if (found) openRun(found)
                      }}
                    />
                    <Lines>
                      {runList.map((run) => (
                        <RunLine key={run.id} run={run} kind={task.kind} now={now} onOpen={() => openRun(run)} />
                      ))}
                    </Lines>
                  </>
                ) : (
                  <p className="text-sm text-muted-foreground">
                    {runs.error ? t("app.error") : runs.data ? t("tasks.runs.none") : t("app.loading")}
                  </p>
                )}
              </section>
            </>
          ) : list.data ? (
            <Empty
              icon={<ListChecks aria-hidden />}
              title={t("tasks.detail.missing.title")}
              description={t("tasks.detail.missing.description")}
            />
          ) : list.error ? (
            <LoadError {...kitProps.loadError} onRetry={list.reload} />
          ) : (
            <p className="text-sm text-muted-foreground">{t("app.loading")}</p>
          )}
        </div>
        {main && <Dock>{main}</Dock>}
      </div>
      {task && part && (
        <TaskEditor
          key={`${task.id}:${part}`}
          part={part}
          task={task}
          refs={refs}
          profiles={profileList}
          now={now}
          zone={zone}
          usage={send.data}
          onClose={() => setPart(undefined)}
          onSaved={() => {
            list.reload()
            send.reload()
          }}
        />
      )}
      {task && deleting && (
        <DeleteQuestion
          title={t("tasks.delete.title", { name: task.name })}
          text={[t(`tasks.delete.${task.kind}`), goes && t("tasks.delete.running")].filter(Boolean).join(" ")}
          onClose={() => setDeleting(false)}
          onConfirm={() => {
            act(tasksDelete({ id: task.id }).then(() => navigate(taskPath(undefined), true)))
          }}
        />
      )}
    </PageShell>
  )
}

export default function TasksPage({ match }: RouteProps) {
  const { id } = match.params
  if (id === undefined) return <TasksOverview />
  const run = runRoute(id)
  return run ? <RunPage key={run} id={run} /> : <TaskPage key={id} id={taskRoute(id) ?? ""} />
}
