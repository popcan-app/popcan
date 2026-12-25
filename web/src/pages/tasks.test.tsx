import { expect, mock, test } from "bun:test"
import type { ReactNode } from "react"
import { renderToStaticMarkup } from "react-dom/server"
import type { RecentItem, Run, SkillRun, Task } from "../api/api.gen"
import { t } from "../i18n"
import { StatusProvider } from "../shell/status"
import { RunDetails } from "./task-run"
import TasksPage from "./tasks"
import { QueueRows, RecentRows, ScheduledRows } from "./tasks-list"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { default: AgentPage } = await import("./agent")

const draw = (node: ReactNode) => renderToStaticMarkup(<StatusProvider>{node}</StatusProvider>)
const match = (params: Record<string, string> = {}) => ({ params, query: new URLSearchParams() })
const task = (id: string, more: Partial<Task> = {}): Task =>
  ({ id, name: `Task ${id}`, kind: "script", enabled: true, profile: 0, ref: "a#b", ...more }) as Task
const recent = (id: string, state: RecentItem["state"], more: Partial<RecentItem> = {}): RecentItem => ({
  kind: "run",
  id,
  at: 1,
  title: "shop#check",
  state,
  ...more,
})

test("the tasks have the filter, both ways to start something, the schedule and the one list", () => {
  const html = draw(<TasksPage match={match()} />)
  for (const text of [
    t("tasks.filter.scripts"),
    t("tasks.filter.agents"),
    t("agent.chats.new"),
    t("tasks.page.new"),
    t("tasks.scheduled.title"),
    t("tasks.recent.title"),
  ])
    expect(html).toContain(text)
})

test("a task, a run and a chat each have a page with a way back to the list", () => {
  for (const page of [
    <TasksPage key="t" match={match({ id: "task_1" })} />,
    <TasksPage key="r" match={match({ id: "run_1" })} />,
    <AgentPage key="c" match={match({ id: "chat_1" })} />,
  ])
    expect(draw(page)).toContain(`aria-label="${t("tasks.page.back")}"`)
})

test("every row says its state in words and is a link to its own page", () => {
  const html = draw(
    <RecentRows
      now={2000}
      tasks={[task("t1", { name: "Morning check" })]}
      items={[
        recent("chat_1", "waiting", { kind: "chat", title: "Buy milk" }),
        recent("run_1", "running", { taskId: "t1" }),
        recent("run_2", "cancelled"),
        recent("run_3", "queued"),
      ]}
    />,
  )
  expect([...html.matchAll(/href="([^"]*)"/g)].map((m) => m[1])).toEqual([
    "/agent/chat_1",
    "/tasks/run_1",
    "/tasks/run_2",
    "/tasks/run_3",
  ])
  for (const text of ["Buy milk", t("ui.taskLink.waitingLabel"), "Morning check"]) expect(html).toContain(text)
  for (const s of ["running", "cancelled", "queued"] as const)
    expect(html).toContain(t(`ui.taskStatusPill.statusLabels.${s}`))
})

test("the queue shows places, and nothing while it is empty", () => {
  const run = { id: "run_9", skill: "shop#check", agent: "You", position: "#2" } as Run
  const html = draw(<QueueRows queued={[run]} />)
  expect(html).toContain("#2")
  expect(html).toContain('href="/tasks/run_9"')
  expect(draw(<QueueRows queued={[]} />)).toBe("")
})

test("a long schedule starts short and says how many there are", () => {
  const tasks = Array.from({ length: 8 }, (_, i) => task(String(i)))
  const html = draw(<ScheduledRows tasks={tasks} now={0} />)
  expect(html).toContain("Task 4")
  expect(html).not.toContain("Task 5")
  expect(html).toContain(t("tasks.scheduled.all", { count: 8 }))
  expect(draw(<ScheduledRows tasks={tasks.slice(0, 5)} now={0} />)).not.toContain("Show all")
  expect(draw(<ScheduledRows tasks={[]} now={0} />)).toContain(t("tasks.list.empty.title"))
})

test("a run shows its steps, error, log, result and the run that went on", () => {
  const run = {
    id: "run_1",
    ref: "shop#check",
    skill: "shop",
    function: "check",
    caller: "You",
    callerKind: "owner",
    status: "failed",
    profile: 0,
    display: 0,
    queuedAt: 1,
    startedAt: 1,
    finishedAt: 3,
    error: "It broke",
    continuedAs: "run_2",
    steps: [{ at: 1, label: "Open the shop" }],
    logs: [{ level: "info", text: "<b>one</b>" }],
    result: { ok: false },
  } as unknown as SkillRun
  const html = draw(<RunDetails run={run} task={task("t1")} now={5000} offsetMinutes={0} />)
  for (const text of ["shop#check", "Task t1", "It broke", "Open the shop", "&lt;b&gt;one", "&quot;ok&quot;: false"])
    expect(html).toContain(text)
  expect(html).toContain(t("tasks.run.openNext"))
})
