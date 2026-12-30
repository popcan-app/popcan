import {
  Button,
  Empty,
  LoadError,
  SectionHeading,
  SourceList,
  TaskLink,
  TaskRow,
  type PageAction,
  type TaskKind,
} from "@popcan/ui"
import { ListChecks, MessageSquare, Plus } from "lucide-react"
import { useState, type ReactNode } from "react"
import { skillsList, tasksList, type RecentItem, type Run, type Task } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { when } from "../lib/format"
import { followLink, navigate } from "../lib/router"
import { useNarrow } from "../lib/use-narrow"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { useShellStatus } from "../shell/status"
import { NewTaskDialog } from "./tasks-new"
import { agentPath, recentPath, runPath } from "./addresses"
import { usePhoneApps } from "./stash/apps"
import {
  approvedRefs,
  describeStart,
  recentDetail,
  readRecent,
  RECENT_PART,
  recentTitle,
  rowSchedule,
  taskPath,
  taskStatus,
  type RecentList,
} from "./tasks-model"

export type TaskFilter = "all" | TaskKind

const RECENT_KINDS = { all: undefined, script: "run", agent: "chat" } as const
const SCHEDULED_SHOWN = 5

const linkStates = { running: "live", waiting: "waiting", failed: "failed" } as const

const statusText = (state: RecentItem["state"]) => kitProps.taskStatusPill.statusLabels[state]

function Part({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="grid min-w-0 content-start gap-1.5">
      <SectionHeading title={title} />
      {children}
    </section>
  )
}

export function QueueRows({ queued }: { queued: readonly Run[] }) {
  if (queued.length === 0) return null
  return (
    <Part title={t("tasks.queue.title")}>
      <SourceList label={t("tasks.queue.title")}>
        {queued.map((r) => (
          <TaskLink
            key={r.id}
            detailed
            title={r.skill}
            state="done"
            doneLabel={statusText("queued")}
            time={[r.position, r.agent, r.app].filter(Boolean).join(" · ")}
            href={runPath(r.id)}
          />
        ))}
      </SourceList>
    </Part>
  )
}

export function ScheduledRows({ tasks, now }: { tasks: readonly Task[]; now: number }) {
  const apps = usePhoneApps()
  const [all, setAll] = useState(false)
  if (tasks.length === 0)
    return (
      <Empty
        icon={<ListChecks aria-hidden />}
        title={t("tasks.list.empty.title")}
        description={t("tasks.list.empty.description")}
      />
    )
  return (
    <>
      <ul className="grid min-w-0 gap-px">
        {tasks.slice(0, all ? undefined : SCHEDULED_SHOWN).map((x) => (
          <li key={x.id} className="min-w-0">
            <TaskRow
              {...kitProps.taskRow}
              name={x.name}
              kind={x.kind}
              schedule={rowSchedule(describeStart(x, apps.nameOf), x)}
              next={x.nextAt ? when(x.nextAt, now) : undefined}
              status={taskStatus(x.lastStatus)}
              enabled={x.enabled}
              onClick={() => navigate(taskPath(x.id))}
            />
          </li>
        ))}
      </ul>
      {!all && tasks.length > SCHEDULED_SHOWN && (
        <Button size="sm" variant="ghost" className="justify-self-start" onClick={() => setAll(true)}>
          {t("tasks.scheduled.all", { count: tasks.length })}
        </Button>
      )}
    </>
  )
}

export function RecentRows({
  items,
  tasks,
  now,
  label = t("tasks.recent.title"),
}: {
  items: readonly RecentItem[]
  tasks: readonly Task[]
  now: number
  label?: string
}) {
  return (
    <SourceList label={label}>
      {items.map((i) => {
        const title = recentTitle(i, tasks)
        const state = i.state in linkStates ? linkStates[i.state as keyof typeof linkStates] : "done"
        const text = statusText(i.state)
        return (
          <TaskLink
            key={i.id}
            detailed
            title={title}
            state={state}
            liveLabel={text}
            waitingLabel={kitProps.taskLink.waitingLabel}
            failedLabel={text}
            doneLabel={text}
            time={[when(i.at, now), ...recentDetail(i, title)].join(" · ")}
            href={recentPath(i)}
          />
        )
      })}
    </SourceList>
  )
}

function Recent({
  kind,
  tasks,
  queued,
  now,
  children,
}: {
  kind: "chat" | "run" | undefined
  tasks: readonly Task[]
  queued: readonly Run[]
  now: number
  /** What stands between the work that goes on and the work that ended */
  children: ReactNode
}) {
  const [count, setCount] = useState(RECENT_PART)
  const [list, setList] = useState<RecentList>()
  const read = useQuery(`tasks-recent:${kind ?? ""}:${count}`, () => readRecent(kind, count), 5000)
  if (read.data && read.data !== list) setList(read.data)
  if (!list)
    return (
      <>
        {children}
        <Part title={t("tasks.recent.title")}>
          {read.error ? (
            <LoadError {...kitProps.loadError} onRetry={read.reload} />
          ) : (
            <p className="px-2 text-sm text-muted-foreground">{t("app.loading")}</p>
          )}
        </Part>
      </>
    )
  const failed = read.error !== undefined && !read.data
  const more = () => (failed ? read.reload() : setCount(count + RECENT_PART))
  const above = new Set(queued.map((r) => r.id))
  const items = list.items.filter((i) => !above.has(i.id))
  const waiting = items.filter((i) => i.state === "waiting")
  const running = items.filter((i) => i.state === "running")
  const ended = items.filter((i) => i.state !== "waiting" && i.state !== "running")
  return (
    <>
      {waiting.length > 0 && (
        <Part title={t("tasks.group.waiting")}>
          <RecentRows items={waiting} tasks={tasks} now={now} label={t("tasks.group.waiting")} />
        </Part>
      )}
      {running.length > 0 && (
        <Part title={t("tasks.group.working")}>
          <RecentRows items={running} tasks={tasks} now={now} label={t("tasks.group.working")} />
        </Part>
      )}
      {children}
      {(ended.length > 0 || items.length === 0 || list.next || failed) && (
        <Part title={t("tasks.recent.title")}>
          {ended.length === 0 && items.length > 0 ? null : ended.length === 0 ? (
            <Empty
              icon={<MessageSquare aria-hidden />}
              title={t("tasks.recent.empty.title")}
              description={t("tasks.recent.empty.description")}
            />
          ) : (
            <RecentRows items={ended} tasks={tasks} now={now} />
          )}
          {failed && (
            <p role="alert" className="px-2 text-sm text-danger">
              {t("tasks.recent.moreFailed")}
            </p>
          )}
          {list.next && (
            <Button size="sm" variant="ghost" className="justify-self-start" loading={read.loading} onClick={more}>
              {t("tasks.recent.more")}
            </Button>
          )}
        </Part>
      )}
    </>
  )
}

/** Everything agents and skills did, do and will do. */
export function TasksOverview() {
  const now = useNow(15_000)
  const narrow = useNarrow()
  const [filter, setFilter] = useState<TaskFilter>("all")
  const [newOpen, setNewOpen] = useState(false)
  const list = useQuery("tasks", () => tasksList(), 15_000)
  const skills = useQuery("skills", () => skillsList())
  const activity = useShellStatus().data?.activity
  const all = list.data ?? []
  const shown = all.filter((x) => filter === "all" || x.kind === filter)
  const queued = filter === "agent" ? [] : (activity?.queued ?? [])
  const chat = {
    id: "chat",
    label: t("agent.chats.new"),
    icon: <MessageSquare aria-hidden />,
    onSelect: () => navigate(agentPath("")),
  }
  const create: PageAction = {
    id: "new",
    label: t("tasks.page.new"),
    icon: <Plus aria-hidden />,
    variant: narrow ? "ghost" : "primary",
    onSelect: () => setNewOpen(true),
  }
  return (
    <PageShell
      section="tasks"
      title={t("tasks.page.title")}
      tabs={{
        label: t("tasks.filter.label"),
        value: filter,
        onChange: (v) => setFilter(v as TaskFilter),
        items: [
          { id: "all", label: t("common.filter.all") },
          { id: "script", label: t("tasks.filter.scripts") },
          { id: "agent", label: t("tasks.filter.agents") },
        ],
      }}
      actions={narrow ? [create] : [chat, create]}
      menu={narrow ? [{ id: chat.id, label: chat.label, icon: chat.icon, onSelect: chat.onSelect }] : undefined}
      status={
        <span className="tabular-nums">
          {t("tasks.page.status", {
            active: all.filter((x) => x.enabled).length,
            running: all.filter((x) => x.lastStatus === "running").length,
          })}
        </span>
      }
    >
      <div className="h-full min-h-0 overflow-y-auto" onClick={followLink}>
        <div className="mx-auto grid w-full max-w-225 min-w-0 gap-6 px-4 py-5">
          <QueueRows queued={queued} />
          <Recent key={filter} kind={RECENT_KINDS[filter]} tasks={all} queued={queued} now={now}>
            <Part title={t("tasks.scheduled.title")}>
              {list.error && !list.data ? (
                <LoadError {...kitProps.loadError} onRetry={list.reload} />
              ) : list.data ? (
                <ScheduledRows key={filter} tasks={shown} now={now} />
              ) : (
                <p className="px-2 text-sm text-muted-foreground">{t("app.loading")}</p>
              )}
            </Part>
          </Recent>
        </div>
      </div>
      <NewTaskDialog
        open={newOpen}
        onOpenChange={setNewOpen}
        refs={approvedRefs(skills.data)}
        onCreated={(x) => navigate(taskPath(x.id))}
      />
    </PageShell>
  )
}
