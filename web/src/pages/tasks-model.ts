import { formatTimeInput, toCron, type RunStep, type Schedule, type TaskStatus } from "@popcan/ui"
import {
  tasksRecent,
  type Chat,
  type DeviceAndroidProfile,
  type Filter,
  type Input as TaskInput,
  type RecentItem,
  type Skill,
  type SkillRun,
  type Task,
  type UsageReport,
} from "../api/api.gen"
import { locale, type MessageKey, t } from "../i18n"
import { limitsOf, type LimitsDraft } from "./settings/send-limits-model"

const num = (s: string, lo: number, hi: number): number | undefined => {
  if (!/^\d{1,2}$/.test(s)) return undefined
  const n = Number(s)
  return n >= lo && n <= hi ? n : undefined
}

/** The version of a task its editor shows: the newest, but never over changes that are not saved. */
export function editedTask(shown: Task, task: Task, dirty: boolean): Task {
  return dirty || shown.updatedAt === task.updatedAt ? shown : task
}

const ALL_DAYS = [0, 1, 2, 3, 4, 5, 6] as const

function weekdays(dow: string): number[] | undefined {
  if (dow === "*") return [...ALL_DAYS]
  const days = dow.split(",").map((d) => num(d, 0, 7))
  if (days.some((d) => d === undefined)) return undefined
  return [...new Set(days.map((d) => (d === 7 ? 0 : (d ?? 0))))].toSorted((a, b) => a - b)
}

function hourSteps(h: string): { first: number; last: number; step: number } | undefined {
  let m = /^(\d{1,2})-(\d{1,2})(?:\/(\d{1,2}))?$/.exec(h)
  if (m) {
    const first = num(m[1] ?? "", 0, 23)
    const end = num(m[2] ?? "", 0, 23)
    const step = m[3] === undefined ? 1 : num(m[3], 1, 23)
    if (first === undefined || end === undefined || step === undefined || end <= first) return undefined
    return { first, last: first + Math.floor((end - first) / step) * step, step }
  }
  m = /^(\d{1,2})\/(\d{1,2})$/.exec(h)
  if (m) {
    const first = num(m[1] ?? "", 0, 23)
    const step = num(m[2] ?? "", 1, 23)
    if (first === undefined || step === undefined || first + step > 23) return undefined
    return { first, last: first + Math.floor((23 - first) / step) * step, step }
  }
  if (!/^\d{1,2}(,\d{1,2}){1,23}$/.test(h)) return undefined
  const hours = h.split(",").map((x) => num(x, 0, 23))
  if (hours.some((x) => x === undefined)) return undefined
  const list = hours as number[]
  const first = list[0] ?? 0
  const step = (list[1] ?? 0) - first
  if (step < 1 || !list.every((x, i) => x === first + i * step)) return undefined
  return { first, last: list.at(-1) ?? first, step }
}

function windowed(m: string, h: string, dow: string): Schedule | undefined {
  const hours = hourSteps(h)
  const days = weekdays(dow)
  if (!hours || !days || days.length === 0) return undefined
  const minute = num(m, 0, 59)
  if (minute !== undefined) {
    return {
      kind: "interval",
      every: hours.step,
      unit: "hours",
      window: { from: hours.first * 60 + minute, to: hours.last * 60 + minute, days },
    }
  }
  const every = m.startsWith("*/") ? num(m.slice(2), 1, 59) : undefined
  if (every === undefined || 60 % every !== 0 || hours.step !== 1) return undefined
  return {
    kind: "interval",
    every,
    unit: "minutes",
    window: { from: hours.first * 60, to: hours.last * 60 + 60 - every, days },
  }
}

const eventKeys: Readonly<Record<string, MessageKey>> = {
  "server-started": "tasks.event.serverStarted",
  "device-started": "tasks.event.deviceStarted",
  "apk-installed": "tasks.event.apkInstalled",
}

export function eventLabel(id: string): string {
  const key = Object.hasOwn(eventKeys, id) ? eventKeys[id] : undefined
  return key ? t(key) : id
}

export type HookKind = Filter["on"]

export const HOOK_KINDS: readonly HookKind[] = ["notification", "file", "mail", "sms", "call", "app-updated"]

const hookKeys: Readonly<Record<HookKind, MessageKey>> = {
  notification: "tasks.hook.kind.notification",
  file: "tasks.hook.kind.file",
  mail: "tasks.hook.kind.mail",
  sms: "tasks.hook.kind.sms",
  call: "tasks.hook.kind.call",
  "app-updated": "tasks.hook.kind.appUpdated",
}

export function hookLabel(kind: string): string {
  return Object.hasOwn(hookKeys, kind) ? t(hookKeys[kind as HookKind]) : kind
}

export const ofApp = (kind: HookKind) => kind === "notification" || kind === "app-updated"

type Names = (app: string) => string

/** The types a task can ask for by name, as the server matches them. */
export const FILE_TYPES = {
  pdf: "application/pdf",
  image: "image/*",
  video: "video/*",
  audio: "audio/*",
  text: "text/*",
} as const

function typeName(type: string): string {
  if (type === FILE_TYPES.pdf) return "pdf"
  const [family = ""] = type.split("/")
  return family !== "pdf" && Object.hasOwn(FILE_TYPES, family) ? family : ""
}

export const FILE_KINDS = ["print", "download", "saved"] as const

function describeFile(h: Filter, app: string): string {
  const type = h.type ?? ""
  const said = { kind: h.kind ?? "", type: typeName(type) }
  const start = app ? t("tasks.hook.text.file", { app, ...said }) : t("tasks.hook.text.fileAny", said)
  const what = type && !said.type ? t("tasks.hook.text.typed", { what: start, type }) : start
  return h.words?.length ? t("tasks.hook.text.named", { what, words: h.words.join(", ") }) : what
}

/** What starts a task, in words. Apps are packages in a filter; names has what the owner calls them. */
export function describeHook(h: Filter, names: Names = (app) => app): string {
  const app = h.app ? names(h.app) : ""
  if (h.on === "file") return describeFile(h, app)
  if (h.on === "app-updated") return t("tasks.hook.text.appUpdated", { app })
  let what = h.on === "notification" ? t("tasks.hook.text.notification", { app }) : hookLabel(h.on)
  if (h.from?.length) what = t("tasks.hook.text.from", { what, from: h.from.join(", ") })
  if (h.words?.length) what = t("tasks.hook.text.words", { what, words: h.words.join(", ") })
  return what
}

export interface HookDraft {
  on: HookKind
  app: string
  from: string
  words: string
  kind: NonNullable<Filter["kind"]> | ""
  type: string
}

export function hookDraft(h: Filter | undefined): HookDraft {
  return {
    on: h?.on ?? "notification",
    app: h?.app ?? "",
    from: h?.from?.join(", ") ?? "",
    words: h?.words?.join(", ") ?? "",
    kind: h?.kind ?? "",
    type: h?.type ?? "",
  }
}

const listed = (s: string) =>
  s
    .split(",")
    .map((x) => x.trim())
    .filter((x) => x !== "")

/** The filter of a draft, or nothing while it would let everything through. */
export function hookOf(d: HookDraft): Filter | undefined {
  if (d.on === "file") {
    const words = listed(d.words)
    const app = d.app.trim()
    if (!app && !d.type && words.length === 0 && (!d.kind || d.kind === "saved")) return undefined
    return {
      on: d.on,
      ...(app && { app }),
      ...(d.kind && { kind: d.kind }),
      ...(d.type && { type: d.type }),
      ...(words.length > 0 && { words }),
    }
  }
  if (ofApp(d.on)) {
    const app = d.app.trim()
    if (!app) return undefined
    if (d.on === "app-updated") return { on: d.on, app }
    return { on: d.on, app, from: listed(d.from), words: listed(d.words) }
  }
  const from = listed(d.from)
  const words = listed(d.words)
  return from.length + words.length > 0 ? { on: d.on, from, words } : undefined
}

export type Start = "schedule" | "every" | "hook" | "hand"

export function startOf(task: Pick<Task, "cron" | "every" | "event" | "hook">): Start {
  if (task.hook) return "hook"
  if (task.every) return "every"
  return task.cron || task.event ? "schedule" : "hand"
}

export function describeStart(task: Pick<Task, "cron" | "every" | "event" | "hook">, names?: Names): string {
  if (task.hook) return describeHook(task.hook, names)
  if (task.every) return describeEvery(everyDraft(task.every))
  return startOf(task) === "hand" ? t("tasks.schedule.hand") : describeSchedule(scheduleOf(task))
}

export const EVERY_PERIODS = ["10m", "15m", "30m", "hourly", "2h", "6h", "daily", "weekly"] as const
export type EveryPeriod = (typeof EVERY_PERIODS)[number]
export type EveryAnchor = "spread" | "around" | "window"

export type EveryDraft = { period: EveryPeriod; anchor: EveryAnchor; at: number; day: number }

const periodKeys: Readonly<Record<EveryPeriod, MessageKey>> = {
  "10m": "tasks.every.period.m10",
  "15m": "tasks.every.period.m15",
  "30m": "tasks.every.period.m30",
  hourly: "tasks.every.period.hourly",
  "2h": "tasks.every.period.h2",
  "6h": "tasks.every.period.h6",
  daily: "tasks.every.period.daily",
  weekly: "tasks.every.period.weekly",
}

const dayCodes = ["sun", "mon", "tue", "wed", "thu", "fri", "sat"] as const

export const periodLabel = (p: EveryPeriod): string => t(periodKeys[p])

/** The periods a task may repeat on: a prompt runs at most every 15 minutes. */
export function everyPeriods(kind: Task["kind"]): EveryPeriod[] {
  return kind === "agent" ? EVERY_PERIODS.filter((p) => p !== "10m") : [...EVERY_PERIODS]
}

export const anchored = (p: EveryPeriod): boolean => p === "daily" || p === "weekly"

/** Reads the server's written form back; anything it cannot read becomes a plain hourly. */
export function everyDraft(spec: string | undefined): EveryDraft {
  const out: EveryDraft = { period: "hourly", anchor: "spread", at: 9 * 60, day: 1 }
  const f = (spec ?? "").trim().toLowerCase().split(/\s+/)
  const period = EVERY_PERIODS.find((p) => p === f[0])
  if (!period) return out
  out.period = period
  if (!anchored(period)) return out
  if (f[1] === "window" && f[2] === "service" && f.length === 3) return { ...out, anchor: "window" }
  if (f[1] !== "around") return out
  let rest = f.slice(2)
  if (period === "weekly" && rest.length === 2) {
    const d = dayCodes.indexOf(rest[0] as (typeof dayCodes)[number])
    if (d < 0) return out
    out.day = d
    rest = rest.slice(1)
  }
  const m = rest.length === 1 ? /^(\d{2}):(\d{2})$/.exec(rest[0] ?? "") : null
  const at = m ? num(m[1] ?? "", 0, 23) : undefined
  const minute = m ? num(m[2] ?? "", 0, 59) : undefined
  if (at === undefined || minute === undefined) return out
  return { ...out, anchor: "around", at: at * 60 + minute }
}

/** The written form the server takes. */
export function everyOf(d: EveryDraft): string {
  if (!anchored(d.period) || d.anchor === "spread") return d.period
  if (d.anchor === "window") return `${d.period} window service`
  const day = d.period === "weekly" ? `${dayCodes[d.day] ?? "mon"} ` : ""
  return `${d.period} around ${day}${formatTimeInput(d.at)}`
}

export function describeEvery(d: EveryDraft): string {
  const period = periodLabel(d.period)
  if (!anchored(d.period) || d.anchor === "spread") return period
  if (d.anchor === "window") return t("tasks.every.summary.window", { period })
  const time = formatTimeInput(d.at)
  if (d.period === "weekly") return t("tasks.every.summary.aroundDay", { period, day: weekdayLabel(d.day), time })
  return t("tasks.every.summary.around", { period, time })
}

/** The skill or the file a task is kept in. */
export function sourceOf(task: Pick<Task, "source">): { kind: "skill" | "file"; slug: string } | undefined {
  const m = /^(skill|file):(.+)$/.exec(task.source ?? "")
  return m?.[2] ? { kind: m[1] as "skill" | "file", slug: m[2] } : undefined
}

const notes: Readonly<Record<string, MessageKey>> = {
  "skipped-editing": "tasks.detail.skippedEditing",
  "no-access": "tasks.detail.noAccess",
  "queue-full": "tasks.detail.queueFull",
  "bad-file": "tasks.detail.badFile",
  "not-allowed": "tasks.detail.notAllowed",
}

/** Why the last event or file of a task came to nothing. */
export function statusNote(s: string | undefined): string | undefined {
  return s !== undefined && Object.hasOwn(notes, s) && notes[s] ? t(notes[s]) : undefined
}

export function fromCron(expr: string): Schedule {
  const f = expr.trim().split(/\s+/)
  const fallback: Schedule = { kind: "cron", expression: expr.trim() }
  if (f.length !== 5) return fallback
  const [m = "", h = "", dom = "", mon = "", dow = ""] = f
  if (dom !== "*" || mon !== "*") return fallback
  const every = (s: string) => (s.startsWith("*/") ? num(s.slice(2), 1, 59) : undefined)
  if (h === "*" && dow === "*") {
    const n = every(m)
    if (n !== undefined) return { kind: "interval", every: n, unit: "minutes" }
    if (m === "0") return { kind: "interval", every: 1, unit: "hours" }
    return fallback
  }
  if (m === "0" && dow === "*") {
    const n = every(h)
    if (n !== undefined && n <= 23) return { kind: "interval", every: n, unit: "hours" }
  }
  const minute = num(m, 0, 59)
  const hour = num(h, 0, 23)
  if (minute === undefined || hour === undefined) return windowed(m, h, dow) ?? fallback
  const at = hour * 60 + minute
  if (dow === "*") return { kind: "daily", at }
  const days = weekdays(dow)
  if (!days) return fallback
  return { kind: "weekly", days, at }
}

const weekdayNames = (() => {
  const f = new Intl.DateTimeFormat(locale, { weekday: "short", timeZone: "UTC" })
  return ALL_DAYS.map((d) => f.format(new Date(Date.UTC(1970, 0, 4 + d))))
})()

export const weekdayLabel = (d: number): string => weekdayNames[d] ?? ""

function dayList(days: readonly number[]): string {
  return days.map((d) => weekdayNames[d] ?? "").join(", ")
}

export function describeSchedule(s: Schedule): string {
  switch (s.kind) {
    case "daily":
      return t("tasks.schedule.daily", { time: formatTimeInput(s.at) })
    case "weekly":
      if (s.days.length === 7) return t("tasks.schedule.daily", { time: formatTimeInput(s.at) })
      return t("tasks.schedule.weekly", { days: dayList(s.days), time: formatTimeInput(s.at) })
    case "interval": {
      const every = t(`tasks.schedule.${s.unit}`, { count: s.every })
      if (!s.window) return every
      const range = { every, from: formatTimeInput(s.window.from), to: formatTimeInput(s.window.to) }
      if (s.window.days.length === 7) return t("tasks.schedule.window", range)
      return t("tasks.schedule.windowDays", { ...range, days: dayList(s.window.days) })
    }
    case "event":
      return eventLabel(s.event)
    case "cron":
      return s.expression
  }
  return ""
}

export function zoneLabel(zone: { name: string; offsetMinutes: number } | undefined): string | undefined {
  if (!zone) return undefined
  const off = Math.trunc(zone.offsetMinutes)
  const abs = Math.abs(off)
  const hm = abs % 60 === 0 ? String(abs / 60) : `${Math.floor(abs / 60)}:${String(abs % 60).padStart(2, "0")}`
  const utc = off === 0 ? "UTC" : `UTC${off < 0 ? "−" : "+"}${hm}`
  const name = zone.name.trim()
  return name && name !== "UTC" && name !== "Local" ? `${name} · ${utc}` : utc
}

const firstSchedule: Schedule = { kind: "daily", at: 9 * 60 }

/** A new task is off and runs daily at 9 until the owner sets it up. undefined while a limit is not one. */
export function newTask(d: {
  name: string
  kind: TaskInput["kind"]
  ref: string
  prompt: string
  limits: LimitsDraft
}): TaskInput | undefined {
  const sendLimits = limitsOf(d.limits)
  if (!sendLimits) return undefined
  return {
    name: d.name,
    kind: d.kind,
    enabled: false,
    cron: toCron(firstSchedule),
    ref: d.kind === "script" ? d.ref : undefined,
    prompt: d.kind === "agent" ? d.prompt : undefined,
    sendLimits,
  }
}

export function scheduleOf(task: { cron?: string; event?: string }): Schedule {
  if (task.event) return { kind: "event", event: task.event }
  return task.cron ? fromCron(task.cron) : { kind: "daily", at: 9 * 60 }
}

const statuses = new Set<string>(["queued", "running", "waiting", "done", "failed", "cancelled", "skipped"])

const passed = new Set<string>(["queued-timeout", "skipped-editing", "no-access", "queue-full", "loop"])

export function taskStatus(s: string | undefined): TaskStatus | undefined {
  if (s === undefined) return undefined
  if (passed.has(s)) return "skipped"
  if (s === "bad-file" || s === "not-allowed") return "failed"
  return statuses.has(s) ? (s as TaskStatus) : undefined
}

/** A run that waited for a sign-in and went on as another run did its part. */
export function runStatus(s: SkillRun["status"]): TaskStatus {
  if (s === "queued-timeout") return "skipped"
  return s === "continued" ? "done" : s
}

export interface RunView {
  id: string
  status: TaskStatus
  startedAt: number
  finishedAt?: number
  error?: string
  continuedAs?: string
  event?: string
  input?: number
  output?: number
  cached?: number
  steps: RunStep[]
}

export function runOfSkill(r: SkillRun): RunView {
  const last = r.steps.length - 1
  const steps: RunStep[] = r.steps.map((s, i) => {
    let status: RunStep["status"] = "done"
    if (i === last && r.status === "running") status = "current"
    if (i === last && r.status === "failed") status = "failed"
    return { id: String(i), label: s.label, status, startedAt: s.at * 1000 }
  })
  return {
    id: r.id,
    status: runStatus(r.status),
    startedAt: r.startedAt ?? r.queuedAt,
    finishedAt: r.finishedAt,
    error: r.error,
    continuedAs: r.continuedAs,
    event: r.event,
    steps,
  }
}

export function runOfChat(c: Chat): RunView {
  const status: TaskStatus = c.status === "running" ? "running" : c.status === "failed" ? "failed" : "done"
  return {
    id: c.id,
    status,
    startedAt: c.createdAt,
    finishedAt: c.status === "running" ? undefined : c.updatedAt,
    error: c.error,
    event: c.event,
    input: c.inputTokens,
    output: c.outputTokens,
    cached: c.cachedTokens,
    steps: [],
  }
}

export function took(r: RunView, nowMs: number): number {
  const end = r.finishedAt ?? Math.floor(nowMs / 1000)
  return Math.max(0, end - r.startedAt) * 1000
}

export function parseParams(text: string): { ok: true; value: unknown } | { ok: false } {
  const s = text.trim()
  if (!s) return { ok: true, value: undefined }
  if (s.length > 8000) return { ok: false }
  try {
    const v: unknown = JSON.parse(s)
    return v !== null && typeof v === "object" && !Array.isArray(v) ? { ok: true, value: v } : { ok: false }
  } catch {
    return { ok: false }
  }
}

export interface TaskBudget {
  taskCost: number
  taskTokens: number
  tokensToday: number
  dailyBudget: number
}

export function budgetOf(
  report: Pick<UsageReport, "rows" | "tokensToday" | "dailyBudget"> | undefined,
  taskId: string,
) {
  if (!report) return undefined
  let taskCost = 0
  let taskTokens = 0
  for (const r of report.rows) {
    if (r.kind !== "task" || r.subject !== taskId) continue
    taskCost += Math.max(0, r.cost)
    taskTokens += Math.max(0, r.input) + Math.max(0, r.output)
  }
  const out: TaskBudget = {
    taskCost,
    taskTokens,
    tokensToday: Math.max(0, report.tokensToday),
    dailyBudget: Math.max(0, report.dailyBudget),
  }
  return out
}

/** The offset of this browser, until the server says its own. */
export const browserOffset = -new Date().getTimezoneOffset()

/** A function that gets an event cannot run without one. */
export const byHand = (task: Pick<Task, "kind" | "hook">): boolean => !(task.kind === "script" && task.hook)

export function approvedRefs(skills: readonly Skill[] | undefined): string[] {
  const out: string[] = []
  for (const s of skills ?? [])
    for (const f of s.functions) if (f.status === "approved" && !f.view) out.push(`${s.slug}#${f.name}`)
  return out
}

const TASK_ID = /^[A-Za-z0-9_-]{1,40}$/

export function taskPath(id: string | undefined): string {
  return id ? `/tasks/${encodeURIComponent(id)}` : "/tasks"
}

export function taskRoute(param: string | undefined): string | undefined {
  return param && TASK_ID.test(param) ? param : undefined
}

const RUN_ID = /^run_[A-Za-z0-9_-]{1,40}$/

/** The run an address of the Tasks page names; anything else there is a task. */
export function runRoute(param: string | undefined): string | undefined {
  return param && RUN_ID.test(param) ? param : undefined
}

export interface RecentList {
  items: readonly RecentItem[]
  /** Where the next part starts; undefined at the end */
  next?: string
}

export const RECENT_PART = 50
const RECENT_MAX = 100

/** The newest rows, all read in one go, so that none of them keeps an old state. */
export async function readRecent(
  kind: "chat" | "run" | undefined,
  count: number,
  ask: typeof tasksRecent = tasksRecent,
): Promise<RecentList> {
  const items = new Map<string, RecentItem>()
  let next: string | undefined
  do {
    const page = await ask({ kind, before: next, limit: Math.min(RECENT_MAX, count - items.size) })
    for (const i of page.items) if (!items.has(i.id)) items.set(i.id, i)
    next = page.next
  } while (next !== undefined && items.size < count)
  return { items: [...items.values()], next }
}

/** The name of a row: the task that started it, or the chat's title or the function. */
export function recentTitle(item: RecentItem, tasks: readonly Pick<Task, "id" | "name">[]): string {
  const task = item.taskId ? tasks.find((x) => x.id === item.taskId) : undefined
  return task?.name || item.title || t("agent.chats.new")
}

/** What stands under the name of a row beside its state. */
export function recentDetail(item: RecentItem, title: string): string[] {
  return [item.title === title ? "" : item.title, item.by ?? "", item.event ? hookLabel(item.event) : ""].filter(
    Boolean,
  )
}

export function madeBy(task: Pick<Task, "agent" | "agentLabel">): string | undefined {
  if (!task.agent) return undefined
  return task.agentLabel || t("tasks.madeBy.agent")
}

export function rowSchedule(schedule: string, task: Pick<Task, "agent" | "agentLabel">): string {
  const name = madeBy(task)
  return name ? t("tasks.list.scheduleBy", { schedule, name }) : schedule
}

export function profileLabel(
  profile: number,
  profiles: readonly Pick<DeviceAndroidProfile, "user" | "name">[] = [],
): string {
  if (profile <= 0) return t("tasks.profile.main")
  const found = profiles.find((p) => p.user === profile)
  return found?.name || t("tasks.profile.item", { id: profile })
}
