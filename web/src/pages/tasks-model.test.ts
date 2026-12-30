import { expect, test } from "bun:test"
import { toCron } from "@popcan/ui"
import type { RecentItem, RecentPage, SkillRun, Task, UsageRow } from "../api/api.gen"
import { recentPath } from "./addresses"
import {
  budgetOf,
  byHand,
  describeHook,
  describeSchedule,
  describeStart,
  everyDraft,
  everyOf,
  everyPeriods,
  fromCron,
  hookDraft,
  hookLabel,
  hookOf,
  madeBy,
  parseParams,
  profileLabel,
  recentDetail,
  readRecent,
  recentTitle,
  rowSchedule,
  runOfSkill,
  runRoute,
  scheduleOf,
  sourceOf,
  startOf,
  taskPath,
  taskRoute,
  statusNote,
  taskStatus,
  took,
  zoneLabel,
  editedTask,
} from "./tasks-model"

test("fromCron recognises the shapes the editor writes", () => {
  const cases: [string, ReturnType<typeof fromCron>][] = [
    ["*/15 * * * *", { kind: "interval", every: 15, unit: "minutes" }],
    ["0 * * * *", { kind: "interval", every: 1, unit: "hours" }],
    ["0 */2 * * *", { kind: "interval", every: 2, unit: "hours" }],
    ["30 8 * * *", { kind: "daily", at: 8 * 60 + 30 }],
    ["0 9 * * 7,1,1", { kind: "weekly", days: [0, 1], at: 9 * 60 }],
    ["0 9 1 * *", { kind: "cron", expression: "0 9 1 * *" }],
    ["61 9 * * *", { kind: "cron", expression: "61 9 * * *" }],
    ["0 9 * * 1-5", { kind: "cron", expression: "0 9 * * 1-5" }],
    ["", { kind: "cron", expression: "" }],
  ]
  for (const [expr, want] of cases) expect(fromCron(expr)).toEqual(want)
})

test("fromCron round-trips through toCron", () => {
  for (const expr of [
    "*/5 * * * *",
    "0 */3 * * *",
    "15 7 * * *",
    "0 18 * * 0,6",
    "0 8-20/2 * * *",
    "30 9-17 * * 1,2,3,4,5",
    "*/15 8-19 * * *",
    "0 6/6 * * *",
    "0 9,17 * * *",
  ]) {
    expect(toCron(fromCron(expr))).toBe(expr)
  }
})

test("fromCron reads windowed intervals", () => {
  const all = [0, 1, 2, 3, 4, 5, 6]
  const cases: [string, ReturnType<typeof fromCron>][] = [
    ["0 8-20/2 * * *", { kind: "interval", every: 2, unit: "hours", window: { from: 480, to: 1200, days: all } }],
    ["0 8-21/2 * * *", { kind: "interval", every: 2, unit: "hours", window: { from: 480, to: 1200, days: all } }],
    ["*/15 8-19 * * 1", { kind: "interval", every: 15, unit: "minutes", window: { from: 480, to: 1185, days: [1] } }],
    ["*/7 8-19 * * *", { kind: "cron", expression: "*/7 8-19 * * *" }],
    ["0 20-8 * * *", { kind: "cron", expression: "0 20-8 * * *" }],
    ["0 8,9,11 * * *", { kind: "cron", expression: "0 8,9,11 * * *" }],
    ["0 8-20/0 * * *", { kind: "cron", expression: "0 8-20/0 * * *" }],
    ["0 99-100 * * *", { kind: "cron", expression: "0 99-100 * * *" }],
    ["0 8-20 * * 9", { kind: "cron", expression: "0 8-20 * * 9" }],
  ]
  for (const [expr, want] of cases) expect(fromCron(expr)).toEqual(want)
})

test("fromCron stays linear on hostile input", () => {
  const long = `0 ${"1,".repeat(5000)}1 * * *`
  const started = performance.now()
  expect(fromCron(long).kind).toBe("cron")
  expect(fromCron("\u202e0 9 * * *").kind).toBe("cron")
  expect(performance.now() - started).toBeLessThan(500)
})

test("describeSchedule says the schedule in words", () => {
  const cases: [Parameters<typeof describeSchedule>[0], string][] = [
    [{ kind: "daily", at: 8 * 60 }, "Every day at 08:00"],
    [{ kind: "weekly", days: [1], at: 9 * 60 }, "Mon at 09:00"],
    [{ kind: "weekly", days: [0, 1, 2, 3, 4, 5, 6], at: 60 }, "Every day at 01:00"],
    [{ kind: "interval", every: 1, unit: "hours" }, "Every hour"],
    [{ kind: "interval", every: 15, unit: "minutes" }, "Every 15 minutes"],
    [
      {
        kind: "interval",
        every: 2,
        unit: "hours",
        window: { from: 480, to: 1200, days: [0, 1, 2, 3, 4, 5, 6] },
      },
      "Every 2 hours, 08:00–20:00",
    ],
    [
      { kind: "interval", every: 2, unit: "hours", window: { from: 480, to: 1200, days: [6, 0] } },
      "Every 2 hours, 08:00–20:00, Sat, Sun",
    ],
    [{ kind: "event", event: "apk-installed" }, "When a new APK is installed"],
    [{ kind: "event", event: "<b>unknown</b>" }, "<b>unknown</b>"],
    [{ kind: "cron", expression: "0 9 1 * *" }, "0 9 1 * *"],
  ]
  for (const [s, want] of cases) expect(describeSchedule(s)).toBe(want)
})

test("scheduleOf prefers the event, then the cron", () => {
  expect(scheduleOf({ event: "device-started", cron: "0 9 * * *" })).toEqual({ kind: "event", event: "device-started" })
  expect(scheduleOf({ cron: "30 8 * * *" })).toEqual({ kind: "daily", at: 510 })
  expect(scheduleOf({})).toEqual({ kind: "daily", at: 540 })
})

test("zoneLabel names the server zone and its offset", () => {
  const cases: [Parameters<typeof zoneLabel>[0], string | undefined][] = [
    [undefined, undefined],
    [{ name: "UTC", offsetMinutes: 0 }, "UTC"],
    [{ name: "Local", offsetMinutes: 60 }, "UTC+1"],
    [{ name: "Europe/Berlin", offsetMinutes: 60 }, "Europe/Berlin · UTC+1"],
    [{ name: "Asia/Kolkata", offsetMinutes: 330 }, "Asia/Kolkata · UTC+5:30"],
    [{ name: "America/St_Johns", offsetMinutes: -150 }, "America/St_Johns · UTC−2:30"],
    [{ name: "", offsetMinutes: -300 }, "UTC−5"],
  ]
  for (const [z, want] of cases) expect(zoneLabel(z)).toBe(want)
})

test("unknown statuses are dropped", () => {
  expect(taskStatus("done")).toBe("done")
  expect(taskStatus("<b>")).toBeUndefined()
  expect(taskStatus("queued-timeout")).toBe("skipped")
  expect(taskStatus("skipped-editing")).toBe("skipped")
  expect(taskStatus(undefined)).toBeUndefined()
})

test("only a skip because of an editor is called one", () => {
  expect(statusNote("skipped-editing")).toBe("Skipped (editing)")
  for (const s of ["skipped", "queued-timeout", "done", undefined]) expect(statusNote(s)).toBeUndefined()
})

test("skill runs map to timeline steps", () => {
  const run: SkillRun = {
    id: "run_1",
    caller: "owner",
    callerKind: "owner",
    display: 0,
    function: "check",
    logs: [],
    profile: 0,
    queuedAt: 100,
    startedAt: 110,
    ref: "weather#check",
    skill: "weather",
    status: "failed",
    steps: [
      { at: 111, label: "a" },
      { at: 112, label: "b" },
    ],
  }
  const v = runOfSkill(run)
  expect(v.steps.map((s) => s.status)).toEqual(["done", "failed"])
  expect(took(v, 120_000)).toBe(10_000)
  expect(took({ ...v, startedAt: 200, finishedAt: 100 }, 0)).toBe(0)
})

test("params must be a JSON object", () => {
  expect(parseParams("")).toEqual({ ok: true, value: undefined })
  expect(parseParams('{"a":1}')).toEqual({ ok: true, value: { a: 1 } })
  for (const bad of ["[1]", "null", "3", "{", "x".repeat(9000)]) expect(parseParams(bad).ok).toBe(false)
})

const row = (kind: UsageRow["kind"], subject: string, cost: number, input: number, output: number): UsageRow => ({
  kind,
  subject,
  cost,
  input,
  output,
  cached: 0,
  failed: 0,
  requests: 1,
  saved: 0,
  seconds: 0,
  plan: 0,
  written: 0,
})

test("budgetOf sums the task's rows and clamps bad numbers", () => {
  expect(budgetOf(undefined, "t1")).toBeUndefined()
  const report = {
    rows: [
      row("task", "t1", 420_000, 1000, 200),
      row("task", "t1", 10_000, 10, 5),
      row("task", "t2", 999_000, 1, 1),
      row("chat", "t1", 999_000, 1, 1),
      row("task", "t1", -5, -100, -100),
    ],
    tokensToday: 1500,
    dailyBudget: -1,
  }
  expect(budgetOf(report, "t1")).toEqual({ taskCost: 430_000, taskTokens: 1215, tokensToday: 1500, dailyBudget: 0 })
})

test("a task route selects only a well-formed id", () => {
  expect(taskPath("task_ab-1")).toBe("/tasks/task_ab-1")
  expect(taskPath(undefined)).toBe("/tasks")
  expect(taskRoute("task_ab-1")).toBe("task_ab-1")
  expect(taskRoute("../x")).toBeUndefined()
  expect(taskRoute("x".repeat(41))).toBeUndefined()
  expect(taskRoute(undefined)).toBeUndefined()
})

const item = (id: string, at: number, more: Partial<RecentItem> = {}): RecentItem => ({
  kind: id.startsWith("chat") ? "chat" : "run",
  id,
  at,
  title: id,
  state: "done",
  ...more,
})

test("a row of the one list opens the chat or the run, and a run's address is no task's", () => {
  expect(recentPath(item("chat_a", 1))).toBe("/agent/chat_a")
  expect(recentPath(item("run_a", 1))).toBe("/tasks/run_a")
  expect(runRoute("run_a")).toBe("run_a")
  expect(runRoute("task_a")).toBeUndefined()
  expect(runRoute(undefined)).toBeUndefined()
})

test("every row that is shown is read again, however many parts it takes", async () => {
  const all = Array.from({ length: 230 }, (_, n) => item(`run_${n}`, 1000 - n, { state: "running" }))
  const limits: number[] = []
  const ask = async ({ before, limit = 50 }: { before?: string; limit?: number } = {}): Promise<RecentPage> => {
    limits.push(limit)
    const from = before ? all.findIndex((i) => i.id === before) + 1 : 0
    const items = all.slice(from, from + limit)
    return { items, next: from + limit < all.length ? items.at(-1)?.id : undefined }
  }
  const list = await readRecent("run", 150, ask)
  expect([list.items.length, list.next, limits]).toEqual([150, "run_149", [100, 50]])
  for (const i of all) i.state = "done"
  expect((await readRecent("run", 150, ask)).items.every((i) => i.state === "done")).toBe(true)
  const whole = await readRecent(undefined, 300, ask)
  expect([whole.items.length, whole.next]).toEqual([230, undefined])
})

test("a row that moved between two parts shows once", async () => {
  const pages = [
    { items: [item("chat_a", 5), item("run_4", 4)], next: "b" },
    { items: [item("chat_a", 3), item("run_1", 1)], next: "c" },
    { items: [] },
  ]
  const list = await readRecent(undefined, 4, async () => pages.shift() ?? { items: [] })
  expect(list.items.map((i) => [i.id, i.at])).toEqual([
    ["chat_a", 5],
    ["run_4", 4],
    ["run_1", 1],
  ])
})

test("a row is named after its task, and says what ran and who started it", () => {
  const run = item("run_a", 1, { title: "shop#check", taskId: "t1", by: "You", event: "sms" })
  expect(recentTitle(run, [{ id: "t1", name: "Check the shop" }])).toBe("Check the shop")
  expect(recentTitle(run, [])).toBe("shop#check")
  expect(recentTitle({ ...run, kind: "chat", title: "" }, [])).toBe("New chat")
  expect(recentDetail(run, "Check the shop")).toEqual(["shop#check", "You", "SMS"])
  expect(recentDetail(run, "shop#check")).toEqual(["You", "SMS"])
})

test("a function that waits for an event is not run by hand", () => {
  const hook = { on: "sms" as const }
  expect(byHand({ kind: "script", hook })).toBe(false)
  expect(byHand({ kind: "agent", hook })).toBe(true)
  expect(byHand({ kind: "script" })).toBe(true)
})

test("tasks an agent made name it", () => {
  expect(madeBy({})).toBeUndefined()
  expect(madeBy({ agent: "agent:builtin", agentLabel: "Claude Code" })).toBe("Claude Code")
  expect(madeBy({ agent: "agent:builtin" })).toBe("An agent")
  expect(rowSchedule("Daily at 08:00", { agent: "agent:builtin", agentLabel: "Claude Code" })).toBe(
    "Daily at 08:00 · by Claude Code",
  )
  expect(rowSchedule("Daily at 08:00", {})).toBe("Daily at 08:00")
})

test("profileLabel formats main and secondary Android profiles", () => {
  expect(profileLabel(0)).toBe("Main (0)")
  expect(profileLabel(10)).toBe("Profile 10")
  expect(profileLabel(10, [{ user: 10, name: "Work" }])).toBe("Work")
  expect(profileLabel(10, [{ user: 10, name: "" }])).toBe("Profile 10")
})

test("a hook reads as what it lets through", () => {
  const cases: [Parameters<typeof describeHook>[0], string][] = [
    [
      { on: "mail", from: ["@shop.example"], words: ["invoice", "receipt"] },
      "Mail from @shop.example with invoice, receipt",
    ],
    [{ on: "notification", app: "com.example.shop", words: ["order"] }, "Notification of com.example.shop with order"],
    [{ on: "app-updated", app: "com.example.shop" }, "Update of com.example.shop"],
    [{ on: "file", kind: "print", type: "application/pdf" }, "When an app prints a PDF"],
    [{ on: "file", app: "com.example.shop", kind: "download" }, "When com.example.shop downloads a file"],
    [{ on: "file", type: "image/*", words: ["cat"] }, "When an app saves a picture named cat"],
  ]
  for (const [hook, want] of cases) {
    expect(describeHook(hook)).toBe(want)
    expect(describeStart({ hook })).toBe(want)
    expect(startOf({ hook })).toBe("hook")
  }
  expect(hookLabel("sms")).toBe("SMS")
  expect(hookLabel("constructor")).toBe("constructor")
  expect(describeStart({})).toBe("By hand")
  expect(startOf({ event: "server-started" })).toBe("schedule")
})

test("a hook that would take everything is no hook", () => {
  const draft = { ...hookDraft(undefined), on: "mail" as const, from: " , " }
  expect(hookOf(draft)).toBeUndefined()
  expect(hookOf({ ...draft, from: "a@shop.example, @bank.example" })).toEqual({
    on: "mail",
    from: ["a@shop.example", "@bank.example"],
    words: [],
  })
  expect(hookOf({ ...draft, on: "notification" })).toBeUndefined()
  expect(hookOf({ ...draft, on: "app-updated", app: " com.example.shop ", from: "x", words: "y" })).toEqual({
    on: "app-updated",
    app: "com.example.shop",
  })
  const hook = { on: "sms" as const, from: ["DHL"], words: ["parcel"] }
  expect(hookOf(hookDraft(hook))).toEqual(hook)
})

test("a file hook has to be as narrow as the server wants it", () => {
  const draft = { ...hookDraft(undefined), on: "file" as const }
  expect(hookOf(draft)).toBeUndefined()
  expect(hookOf({ ...draft, from: "left from another kind" })).toBeUndefined()
  expect(hookOf({ ...draft, kind: "saved" })).toBeUndefined()
  expect(hookOf({ ...draft, kind: "print" })).toEqual({ on: "file", kind: "print" })
  const hook = {
    on: "file" as const,
    app: "com.example.shop@10",
    kind: "saved" as const,
    type: "image/*",
    words: ["a"],
  }
  expect(hookOf(hookDraft(hook))).toEqual(hook)
})

const names = (app: string) => (app === "com.example.browser" ? "Chrome" : app)

test("a file hook names the app as the owner knows it", () => {
  const hook = { on: "file" as const, app: "com.example.browser", kind: "print" as const, type: "application/pdf" }
  expect(describeHook(hook, names)).toBe("When Chrome prints a PDF")
  expect(describeStart({ hook }, names)).toBe("When Chrome prints a PDF")
  expect(describeHook({ ...hook, type: "application/x-odd" }, names)).toBe(
    "When Chrome prints a file of type application/x-odd",
  )
  expect(describeHook({ ...hook, type: "image/png" }, names)).toBe("When Chrome prints a picture")
})

test("a task says where it is kept and why nothing ran", () => {
  expect(sourceOf({ source: "skill:com-example-shop" })).toEqual({ kind: "skill", slug: "com-example-shop" })
  expect(sourceOf({ source: "file:digest" })).toEqual({ kind: "file", slug: "digest" })
  expect(sourceOf({})).toBeUndefined()
  for (const s of ["no-access", "queue-full", "loop"]) expect(taskStatus(s)).toBe("skipped")
  for (const s of ["bad-file", "not-allowed"]) expect(taskStatus(s)).toBe("failed")
  expect(statusNote("no-access")).toBe("Settings keep this from skills and agents")
  expect(statusNote("toString")).toBeUndefined()
  expect(statusNote(undefined)).toBeUndefined()
})

test("every reads back what it writes and refuses what the server would", () => {
  for (const spec of [
    "10m",
    "hourly",
    "6h",
    "daily",
    "daily around 07:30",
    "weekly around fri 18:00",
    "daily window service",
    "weekly window service",
  ]) {
    expect(everyOf(everyDraft(spec))).toBe(spec)
  }
  expect(everyOf(everyDraft("hourly around 07:00"))).toBe("hourly")
  expect(everyOf(everyDraft("monthly"))).toBe("hourly")
  expect(everyOf(everyDraft("daily around 24:00"))).toBe("daily")
  expect(everyOf(everyDraft("weekly around xyz 07:00"))).toBe("weekly")
  expect(everyOf({ period: "2h", anchor: "around", at: 60, day: 1 })).toBe("2h")
  expect(everyOf({ period: "weekly", anchor: "around", at: 7 * 60, day: 0 })).toBe("weekly around sun 07:00")
})

test("a prompt never repeats every 10 minutes", () => {
  expect(everyPeriods("agent")).not.toContain("10m")
  expect(everyPeriods("script")).toContain("10m")
})

test("a repeating task starts and reads as every", () => {
  expect(startOf({ every: "daily around 07:00" })).toBe("every")
  expect(describeStart({ every: "daily around 07:00" })).toBe("Every day, around 07:00")
  expect(describeStart({ every: "30m" })).toBe("Every 30 minutes")
  expect(describeStart({ every: "daily window service" })).toBe("Every day, in service time")
  expect(describeStart({ every: "weekly around mon 09:00" })).toMatch(/^Every week, .+ around 09:00$/)
})

const at = (updatedAt: number) => ({ id: "t", updatedAt }) as Task

test("a task that changes elsewhere never replaces unsaved edits", () => {
  const [old, fresh] = [at(1), at(2)]
  expect(editedTask(old, fresh, true)).toBe(old)
  expect(editedTask(old, fresh, false)).toBe(fresh)
  expect(editedTask(old, at(1), false)).toBe(old)
})
