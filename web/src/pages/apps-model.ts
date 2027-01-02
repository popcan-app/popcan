import { groupApps, type ApkVerdict, type AppState, type AppUpdateStatus, type RunStep } from "@popcan/ui"
import type {
  AppAsk,
  AppEvent,
  AppFile,
  AppJob,
  AppJobs,
  AppOverview,
  AppPhone,
  AppRow,
  AppRule,
  AppUpdates,
  AppUpdateView,
  AppUse,
  ChatItem,
  DevicePackage,
  PhoneDownload,
  PhoneFault,
  Skill,
  SkillRun,
} from "../api/api.gen"
import { ApiError } from "../api/request"
import { type MessageKey, t } from "../i18n"
import { errorText as told } from "../lib/act"
import type { Group } from "../lib/app-settings"
import { bytes, clock, when } from "../lib/format"
import { match } from "../lib/router"

export const TABS = ["now", "permissions", "history", "app"] as const
export type Tab = (typeof TABS)[number]

export const SHOWS = ["all", "installed", "updates"] as const
export type Show = (typeof SHOWS)[number]

export function isShow(v: string): v is Show {
  return SHOWS.some((s) => s === v)
}

export type AppsView =
  | { kind: "list"; show: Show; source: string; q: string }
  | { kind: "file" }
  | { kind: "store"; source: string; id: string }
  | { kind: "app"; app: string; tab: Tab }

const TAB_PATHS: Readonly<Record<string, Tab>> = { permissions: "permissions", history: "history", app: "app" }

export function viewOf(location: string): AppsView {
  const store = match("/apps/store/:source/:id", location)
  if (store) return { kind: "store", source: store.params["source"] ?? "", id: store.params["id"] ?? "" }
  const path = location.split("?")[0]?.replace(/\/+$/, "")
  const q = new URLSearchParams(location.split("?")[1] ?? "")
  const show = SHOWS.find((s) => s !== "all" && path === `${LIST_PATH}/${s}`)
  if (show) return listView(show, q)
  if (path === FILE_PATH) return { kind: "file" }
  const tab = match("/apps/:app/:tab", location)
  const app = tab ?? match("/apps/:app", location)
  if (app) return { kind: "app", app: app.params["app"] ?? "", tab: TAB_PATHS[tab?.params["tab"] ?? ""] ?? "now" }
  return listView("all", q)
}

export const LIST_PATH = "/apps"
export const FILE_PATH = "/apps/file"

function listView(show: Show, q: URLSearchParams): AppsView {
  return { kind: "list", show, source: q.get("source") ?? "", q: q.get("q") ?? "" }
}

export function listPath(show: Show, source = "", q = ""): string {
  const base = show === "all" ? LIST_PATH : `${LIST_PATH}/${show}`
  const p = new URLSearchParams()
  if (source) p.set("source", source)
  if (q.trim()) p.set("q", q)
  const s = p.toString()
  return s ? `${base}?${s}` : base
}

export function appPath(app: string, tab: Tab = "now"): string {
  const base = `/apps/${encodeURIComponent(app).replace("%40", "@")}`
  return tab === "now" ? base : `${base}/${tab}`
}

export type MainHolder = "agent" | "paused" | undefined

/** Whether an agent works on the phone's main screen, where the owner opens apps, or waits there for the owner. */
export function mainHolder(apps: readonly Pick<AppRow, "use">[]): MainHolder {
  const held = apps.flatMap((a) => (a.use?.display === 0 && a.use.kind !== "owner" ? [a.use] : []))
  if (held.length === 0) return undefined
  return held.every((u) => u.paused) ? "paused" : "agent"
}

export function senderApp(senderKey: string): string | undefined {
  const app = senderKey.startsWith("app:") ? senderKey.slice(4) : ""
  return app.includes(".") ? app : undefined
}

export function iconUrl(pkg: string): string {
  return `/api/v1/device/apps/${encodeURIComponent(pkg)}/icon`
}

export function nameOf(a: { label: string; package: string; user: number }): string {
  const name = a.label || a.package
  return a.user > 0 ? t("apps.copy.name", { name, id: a.user }) : name
}

type Noted = { package: string; user?: number; appLabel?: string }

/** The app or copy that posted a notification, as its page is addressed. */
export function noteApp(n: Noted): string {
  return n.user ? `${n.package}@${n.user}` : n.package
}

export function noteName(n: Noted): string {
  return nameOf({ label: n.appLabel ?? "", package: n.package, user: n.user ?? 0 })
}

/** What is asked before the data of an app goes: whose data it is, and that the others keep theirs. */
export function clearQuestion(
  row: { label: string; package: string; user: number },
  profile: string | undefined,
  copies: number,
): { title: string; lines: string[] } {
  const title =
    row.user > 0 && profile
      ? t("apps.storage.clearCopyTitle", { name: row.label || row.package, profile })
      : t("apps.storage.clearTitle", { name: nameOf(row) })
  const lines = [t("apps.storage.clearText")]
  if (copies > 1) lines.push(t("apps.storage.clearOthers"))
  return { title, lines }
}

/** Removing the main app removes it from every profile. */
export function removeQuestion(copies: number): string {
  return t(copies > 1 ? "apps.stop.removeAllQuestion" : "apps.stop.removeQuestion")
}

const STATES: Record<AppRow["state"], AppState> = {
  ask: "needs-you",
  you: "you",
  agent: "agent",
  installing: "installing",
  next: "next",
  off: "off",
  ready: "ready",
}

type Held = Pick<AppRow, "state" | "use">

export function stateOf(row: Held): AppState {
  return row.state === "agent" && row.use?.paused ? "you" : STATES[row.state]
}

/** Who holds the screen, which can be the owner while a request still waits. */
export function screenState(row: Held): AppState {
  return row.use?.paused ? "you" : stateOf(row)
}

/** The display to show, or undefined while the app is on none. */
export function liveDisplay(row: Held): number | undefined {
  const s = screenState(row)
  return row.use && (s === "you" || s === "agent" || s === "needs-you") ? row.use.display : undefined
}

export type Filter = "yours" | "system"
export const FILTERS: readonly { value: Filter; label: MessageKey }[] = [
  { value: "yours", label: "apps.filter.yours" },
  { value: "system", label: "apps.filter.phoneOwn" },
]

export function isFilter(v: string): v is Filter {
  return FILTERS.some((f) => f.value === v)
}

const BUSY = new Set<AppRow["state"]>(["ask", "you", "agent", "next", "installing"])

export function shownApps(apps: readonly AppRow[], filter: Filter, query: string): AppRow[] {
  const q = query.trim().toLowerCase()
  if (q) return apps.filter((a) => nameOf(a).toLowerCase().includes(q) || a.package.toLowerCase().includes(q))
  if (filter === "system") return apps.filter((a) => a.system)
  return apps.filter((a) => !a.system || BUSY.has(a.state))
}

export const FIRST_ROWS = 6

/** The apps of the phone that stand above the store: those with news first, the others behind "Show all". */
export function firstRows(rows: readonly AppRow[]): AppRow[] {
  return rows.toSorted((a, b) => newsRank(a) - newsRank(b)).slice(0, FIRST_ROWS)
}

function newsRank(r: AppRow): number {
  return r.job ? 0 : hasUpdate(r) ? 1 : 2
}

/** Copies in Android profiles are updated with their app. */
export function hasUpdate(row: Pick<AppRow, "update" | "user">): boolean {
  return row.update !== undefined && row.user === 0
}

/** The apps with a newer version, those without an icon included, which the list of apps leaves out. */
export function updateRows(rows: readonly AppRow[], items: readonly AppUpdateView[]): AppRow[] {
  const news = new Set(items.map((u) => u.package))
  const here = new Set(rows.map((r) => r.package))
  const bare = items
    .filter((u) => !here.has(u.package))
    .map((u): AppRow => ({
      app: u.package,
      asks: [],
      colour: u.colour,
      enabled: true,
      label: u.label,
      package: u.package,
      state: "ready",
      system: false,
      unread: 0,
      user: 0,
      versionCode: u.installedCode,
      versionName: u.installedName,
    }))
  return [...rows.filter((r) => hasUpdate(r) || (r.user === 0 && news.has(r.package))), ...bare]
}

/** The new answer of the server with the rows of the old one where nothing changed, so that only the others are drawn. */
export function sameRows(before: readonly AppRow[], now: readonly AppRow[]): AppRow[] {
  const old = new Map(before.map((r) => [r.app, r]))
  return now.map((r) => {
    const had = old.get(r.app)
    return had && JSON.stringify(had) === JSON.stringify(r) ? had : r
  })
}

/** Apps an agent, the owner or a question holds now. */
export function busyRows(rows: readonly AppRow[]): AppRow[] {
  return groupApps(rows.map((row) => ({ row, state: stateOf(row) })))
    .filter((g) => g.id === "needs-you" || g.id === "in-use" || g.id === "next")
    .flatMap((g) => g.apps.map((a) => a.row))
}

export function rowStatus(row: AppRow, news: AppUpdateView | undefined): AppUpdateStatus | undefined {
  const job = row.job ?? (row.user === 0 ? news?.job : undefined)
  if (job) return updateStatus(job, undefined)
  return hasUpdate(row) || (news && row.user === 0) ? updateStatus(undefined, news?.failed) : undefined
}

/** Whether somebody looked for a newer version of the app and there is none. */
export function isCurrent(row: AppRow, updates: AppUpdates | undefined): boolean {
  if (!updates || row.system || row.user > 0 || row.state !== "ready") return false
  const looked = updates.checkedAt !== undefined || updates.store?.at !== undefined
  return looked && !updates.files.some((f) => f.package === row.package)
}

export function packageOf(app: string): string {
  return app.split("@")[0] ?? app
}

/** An app that installs now and is not on the phone yet, as a row of the list. */
export function incomingRow(job: AppJob): AppRow {
  const user = job.users && !job.users.includes(0) ? (job.users[0] ?? 0) : 0
  return {
    app: user > 0 ? `${job.app}@${user}` : job.app,
    asks: [],
    enabled: true,
    job,
    label: job.label || job.name || job.app,
    package: packageOf(job.app),
    state: "installing",
    system: false,
    unread: 0,
    user,
    versionCode: job.versionCode ?? 0,
    versionName: job.versionName,
  }
}

/** A package without an icon, which the list leaves out, as a row for its own page. */
export function packageRow(p: DevicePackage): AppRow {
  return {
    app: p.package,
    asks: [],
    enabled: p.enabled,
    label: "",
    package: p.package,
    state: p.enabled ? "ready" : "off",
    system: p.system,
    unread: 0,
    user: 0,
    versionCode: p.versionCode,
    versionName: p.versionName,
  }
}

export function allRows(o: Pick<AppOverview, "apps" | "incoming">): AppRow[] {
  const here = new Set(o.apps.map((a) => a.app))
  return [...o.apps, ...o.incoming.map(incomingRow).filter((r) => !here.has(r.app))]
}

const WORK: Record<NonNullable<AppUse["startedBy"]>, MessageKey> = {
  owner: "apps.work.owner",
  agent: "apps.work.agent",
  client: "apps.work.client",
  task: "apps.work.task",
  hook: "apps.work.hook",
  widget: "apps.work.widget",
  page: "apps.work.page",
  wallet: "apps.work.wallet",
}

export function workTitle(u: AppUse): string {
  if (u.title) return u.title
  if (u.startedBy && u.startedBy !== "owner" && u.startedBy !== "agent" && u.startedBy !== "client")
    return t(WORK[u.startedBy])
  if (u.label) return u.label
  return t(u.startedBy ? WORK[u.startedBy] : "apps.work.other")
}

const STARTED: Record<NonNullable<AppUse["startedBy"]>, MessageKey> = {
  owner: "apps.started.owner",
  agent: "apps.started.agent",
  client: "apps.started.client",
  task: "apps.started.task",
  hook: "apps.started.hook",
  widget: "apps.started.widget",
  page: "apps.started.page",
  wallet: "apps.started.wallet",
}

export function startedText(u: AppUse, nowMs: number): string | undefined {
  const time = u.since ? when(u.since, nowMs) : "none"
  if (u.startedBy) return t(STARTED[u.startedBy], { time })
  return u.since ? t("apps.started.since", { time }) : undefined
}

const WAITS: Record<string, MessageKey> = {
  "phone-off": "apps.job.waits.phoneOff",
  agent: "apps.job.waits.agent",
  owner: "apps.job.waits.owner",
  source: "apps.job.waits.source",
  backup: "apps.job.waits.backup",
}

const FAILS: Record<string, MessageKey> = {
  removed: "apps.job.failed.removed",
  restored: "apps.job.failed.restored",
  checksum: "apps.job.failed.checksum",
  download: "apps.job.failed.download",
  timeout: "apps.job.failed.timeout",
  source: "apps.job.failed.source",
  "no-source": "apps.job.failed.noSource",
  "other-app": "apps.job.failed.otherApp",
  "other-signer": "apps.job.failed.otherSigner",
  signature: "apps.job.failed.otherSigner",
  older: "apps.job.failed.older",
  already: "apps.job.failed.already",
  incompatible: "apps.job.failed.incompatible",
  unreadable: "apps.job.failed.unreadable",
  "other-version": "apps.job.failed.otherVersion",
  expired: "apps.job.failed.expired",
  gone: "apps.job.failed.gone",
  not_found: "apps.job.failed.gone",
  not_owned: "apps.job.failed.notOwned",
  not_supported: "apps.job.failed.incompatible",
  outdated: "apps.job.failed.otherVersion",
  "other-source": "apps.job.failed.otherSource",
  rate_limited: "apps.job.failed.rateLimited",
  "rate-limited": "apps.job.failed.rateLimited",
  network: "apps.job.failed.source",
  upstream: "apps.job.failed.source",
  unreachable: "apps.job.failed.source",
  broken: "apps.job.failed.source",
  off: "apps.job.failed.storeOff",
  "signed-out": "apps.job.failed.signedOut",
  mode_required: "apps.job.failed.signedOut",
  account_required: "apps.job.failed.signedOut",
  account_unknown: "apps.job.failed.signedOut",
  consent_required: "apps.job.failed.signedOut",
  sign_in_required: "apps.job.failed.signedOut",
  integrity: "apps.job.failed.checksum",
  interrupted: "apps.job.failed.stopped",
  loading: "apps.job.failed.stopped",
  busy: "apps.job.failed.stopped",
  night: "apps.job.failed.night",
  refused: "apps.job.failed.refused",
  "phone-off": "apps.job.failed.phoneOff",
  storage: "apps.job.failed.space",
  invalid: "apps.job.failed.unreadable",
  downgrade: "apps.job.failed.older",
  conflict: "apps.job.failed.already",
  blocked: "apps.job.failed.refused",
  aborted: "apps.job.failed.stopped",
  sign_in_failed: "apps.job.failed.signedOut",
  "no-profile": "apps.job.failed.noProfile",
  "main-only": "apps.job.failed.mainOnly",
  unsupported: "apps.job.failed.refused",
}

function lookup(map: Record<string, MessageKey>, code: string | undefined): MessageKey | undefined {
  return code && Object.hasOwn(map, code) ? map[code] : undefined
}

export function waitText(reason: string | undefined): string {
  return t(lookup(WAITS, reason) ?? "apps.job.waits.other")
}

export function failText(reason: string | undefined): string {
  const key = lookup(FAILS, reason)
  if (key) return t(key)
  return reason && reason !== "internal" && reason !== "failed"
    ? t("apps.job.failed.code", { code: reason })
    : t("apps.job.failed.other")
}

const FAILED_SHOWN_S = 24 * 60 * 60

/** The last install of an app, when it ended badly and nothing came after it. */
export function lastFailure(jobs: AppJobs | undefined, pkg: string, nowMs: number): AppJob | undefined {
  if (!jobs || jobs.active.some((j) => j.app === pkg)) return undefined
  const last = jobs.last.find((j) => j.app === pkg)
  if (!last || (last.status !== "failed" && !(last.status === "cancelled" && last.reason))) return undefined
  return nowMs / 1000 - (last.finishedAt ?? last.updatedAt) < FAILED_SHOWN_S ? last : undefined
}

export function jobShare(job: AppJob): number | null {
  return job.status === "downloading" && job.size && job.received !== undefined
    ? Math.min(1, job.received / job.size)
    : null
}

export function jobText(job: AppJob): string {
  switch (job.status) {
    case "queued":
      return t("apps.job.queued")
    case "waiting":
      return waitText(job.reason)
    case "downloading":
      return job.size && job.received !== undefined
        ? t("apps.job.downloadingOf", { received: bytes(job.received), size: bytes(job.size) })
        : t("apps.job.downloading")
    case "installing":
      return t("apps.job.installing")
    case "done":
      return t("apps.job.done")
    default:
      return failText(job.reason)
  }
}

export function updateStatus(job: AppJob | undefined, failed: AppJob | undefined): AppUpdateStatus {
  switch (job?.status) {
    case "queued":
      return { kind: "waiting", reason: t("apps.job.queued") }
    case "waiting":
      return { kind: "waiting", reason: waitText(job.reason) }
    case "downloading":
      return { kind: "downloading", progress: jobShare(job) }
    case "installing":
      return { kind: "installing" }
    case "done":
      return { kind: "done" }
    case "failed":
    case "cancelled":
      return { kind: "failed", reason: failText(job.reason) }
    default:
      return failed ? { kind: "failed", reason: failText(failed.reason) } : { kind: "available" }
  }
}

/** A job can be stopped until its file goes into the phone. */
export function canCancel(job: AppJob | undefined): boolean {
  return job?.status === "queued" || job?.status === "waiting" || job?.status === "downloading"
}

export function askText(a: AppAsk | undefined): string {
  if (a?.title) return a.title
  return t(a?.kind === "sign-in" ? "apps.line.signIn" : "apps.line.ask")
}

function lastText(row: Pick<AppRow, "lastUse">, nowMs: number): string | undefined {
  const last = row.lastUse
  if (!last) return undefined
  const time = when(last.at, nowMs)
  if (last.kind === "owner") return t("apps.line.lastYou", { time })
  if (last.kind === "popcan") return t("apps.line.last", { time })
  return t("apps.line.lastBy", { who: last.label || t(`apps.actor.${last.kind}`), time })
}

/** The one line under the name of an app. */
export function lineOf(row: AppRow, nowMs: number): string | undefined {
  if (row.state === "ask") return askText(row.asks[0])
  if (row.use?.paused) return t("apps.line.agentWaits")
  if (row.state === "agent" && row.use) return workTitle(row.use)
  if (row.state === "installing" && row.job) return jobText(row.job)
  if (row.state === "next" && row.next)
    return row.next.position
      ? t("apps.line.next", { work: workTitle(row.next), position: row.next.position })
      : workTitle(row.next)
  if (row.state === "ready") return lastText(row, nowMs)
  return undefined
}

export type PhoneTrouble = "off" | "stopped" | "starting" | "failed" | "missing" | "silent"

export function phoneTrouble(p: AppPhone): PhoneTrouble | undefined {
  if (p.state !== "running") return p.state === "stopped" && p.off ? "off" : p.state
  return p.connected ? undefined : "silent"
}

const TROUBLES: Record<PhoneTrouble, { title: MessageKey; text: MessageKey }> = {
  off: { title: "apps.phone.stopped", text: "apps.phone.off.text" },
  stopped: { title: "apps.phone.stopped", text: "apps.phone.stoppedText" },
  starting: { title: "apps.phone.starting", text: "apps.phone.startingText" },
  failed: { title: "apps.phone.failed", text: "apps.phone.failedText" },
  missing: { title: "apps.phone.missing", text: "apps.phone.missingText" },
  silent: { title: "apps.phone.silent", text: "apps.phone.silentText" },
}

export function troubleText(p: PhoneTrouble): { title: string; text: string } {
  return { title: t(TROUBLES[p].title), text: t(TROUBLES[p].text) }
}

const FAULTS: Record<NonNullable<PhoneFault["code"]>, MessageKey> = {
  host: "apps.phone.fault.host",
  engine: "apps.phone.fault.engine",
  refused: "apps.phone.fault.refused",
  memory: "apps.phone.fault.memory",
  exited: "apps.phone.fault.exited",
  silent: "apps.phone.fault.silent",
  download: "apps.phone.fault.download",
  signature: "apps.phone.fault.signature",
  space: "apps.phone.fault.space",
}

/** Why the phone is not up, in words; nothing while the server knows no reason. */
export function faultText(f: PhoneFault | undefined): string | undefined {
  if (!f?.code || !Object.hasOwn(FAULTS, f.code)) return undefined
  return t(FAULTS[f.code], { reason: f.reason ?? "", code: f.exit ?? 0 })
}

const MISSED: Record<NonNullable<PhoneDownload["code"]>, MessageKey> = {
  space: "apps.phone.download.spaceText",
  signature: "apps.phone.download.signatureText",
  failed: "apps.phone.download.failedText",
}

/** What the owner is told while the phone's Android is not here yet, or a newer one comes beside the phone. A failed one that the phone waits for is its fault instead. */
export function downloadText(
  d: PhoneDownload | undefined,
  off: boolean,
): { title: string; text: string; failed: boolean } | undefined {
  if (!d) return undefined
  if (d.update) {
    if (d.state === "failed")
      return {
        title: t("apps.phone.download.updateFailed"),
        text: t("apps.phone.download.updateFailedText"),
        failed: true,
      }
    return d.unpacking
      ? { title: t("apps.phone.download.unpacking"), text: t("apps.phone.download.updateUnpackText"), failed: false }
      : { title: t("apps.phone.download.updateTitle"), text: t("apps.phone.download.updateText"), failed: false }
  }
  if (d.state === "failed")
    return off
      ? {
          title: t("apps.phone.download.failed"),
          text: t(MISSED[d.code ?? "failed"]),
          failed: true,
        }
      : undefined
  if (d.unpacking)
    return { title: t("apps.phone.download.unpacking"), text: t("apps.phone.download.unpackText"), failed: false }
  return {
    title: t("apps.phone.download.title"),
    text: t(off ? "apps.phone.download.aheadText" : "apps.phone.download.text"),
    failed: false,
  }
}

/** Whether the phone is down against the owner's wish, so its reason is worth asking for. */
export function hasFault(p: PhoneTrouble | undefined): boolean {
  return p === "stopped" || p === "failed" || p === "missing" || p === "silent"
}

export function needsStart(p: PhoneTrouble | undefined): boolean {
  return p === "off" || p === "stopped" || p === "failed" || p === "missing"
}

export function phoneLine(p: AppPhone): string {
  const trouble = phoneTrouble(p)
  if (trouble) return troubleText(trouble).title
  return p.usedBytes !== undefined && p.allBytes
    ? t("apps.phone.onUsed", { used: bytes(p.usedBytes), total: bytes(p.allBytes) })
    : t("apps.phone.on")
}

/** What turning the phone off means; the download of an update is not ended by it. */
export const stopText = (d: PhoneDownload | undefined): string =>
  d?.update ? `${t("apps.phone.stop.text")} ${t("apps.phone.stop.updateText")}` : t("apps.phone.stop.text")

const MAX_STEPS = 12

export function runSteps(run: SkillRun): RunStep[] {
  const ends = run.finishedAt !== undefined
  const failed = run.status === "failed"
  return run.steps.map((s, i, all) => {
    const last = i === all.length - 1
    return {
      id: `${i}:${s.at}`,
      label: s.label,
      status: !last || (ends && !failed) ? "done" : failed ? "failed" : "current",
    }
  })
}

function words(tool: string): string {
  const text = tool.replace(/[._-]+/g, " ").trim()
  return text.charAt(0).toUpperCase() + text.slice(1)
}

/** What an agent did since the last message of the chat, as steps. */
export function chatSteps(items: readonly ChatItem[], running: boolean): RunStep[] {
  const from = items.findLastIndex((i) => i.role === "you" || i.role === "client" || i.role === "popcan")
  const tools = items.slice(from + 1).flatMap((i) => (i.tool ? [{ id: i.id, tool: i.tool }] : []))
  return tools.slice(-MAX_STEPS).map(({ id, tool }, i, all) => ({
    id,
    label: tool.summary || words(tool.name),
    status:
      tool.status === "running"
        ? running
          ? "current"
          : "skipped"
        : tool.status === "error"
          ? "failed"
          : i === all.length - 1 && running
            ? "current"
            : "done",
  }))
}

export interface AppSkillRun {
  id: string
  slug: string
  fn: string
  label: string
  description?: string
  params: boolean
}

/** Skills of the app with nothing to run: drafts, turned off, or waiting for the owner. */
export function idleSkills(skills: readonly Skill[], pkg: string): { slug: string; label: string }[] {
  const run = new Set(skillsFor(skills, pkg).map((s) => s.slug))
  return skills
    .filter((s) => ofApp(s, pkg) && !run.has(s.slug))
    .map((s) => ({ slug: s.slug, label: s.meta.name || s.slug }))
}

function ofApp(s: Skill, pkg: string): boolean {
  return s.app === pkg || (s.meta.apps ?? []).includes(pkg)
}

function asksForParams(schema: unknown): boolean {
  if (typeof schema !== "object" || schema === null) return false
  const s = schema as { properties?: unknown; required?: unknown }
  return Array.isArray(s.required) && s.required.length > 0
}

export function skillsFor(skills: readonly Skill[], pkg: string): AppSkillRun[] {
  return skills
    .filter((s) => s.state === "active" && ofApp(s, pkg))
    .flatMap((s) =>
      s.functions
        .filter((f) => f.status === "approved" && !f.view)
        .map((f) => ({
          id: `${s.slug}/${f.name}`,
          slug: s.slug,
          fn: f.name,
          label: f.why || words(f.name),
          description: s.meta.name || s.slug,
          params: asksForParams(f.params),
        })),
    )
}

const PLAIN_NAME = /^[\p{L}\p{N}][\p{L}\p{M}\p{N} &'+._-]{0,39}$/u

/** The name to say to an agent: the maker of an app chooses it, and it must not read as words of the owner. */
export function toldName(name: string, pkg: string): string {
  return PLAIN_NAME.test(name) ? name : pkg
}

export function aboutApp(name: string, pkg: string, text: string): string {
  return t("apps.tell.about", { name: toldName(name, pkg), package: pkg, text })
}

const ACTS: Record<AppRule["act"], { label: MessageKey; description: MessageKey }> = {
  open: { label: "apps.rules.open", description: "apps.rules.openText" },
  send: { label: "apps.rules.send", description: "apps.rules.sendText" },
  pay: { label: "apps.rules.pay", description: "apps.rules.payText" },
  delete: { label: "apps.rules.delete", description: "apps.rules.deleteText" },
}

export function ruleText(r: AppRule): { label: string; lines: string[] } {
  const lines = [t(ACTS[r.act].description)]
  if (r.level !== "" && r.level !== r.effective) lines.push(t("apps.rules.stricter"))
  if (r.why === "limits") lines.push(t("apps.rules.limits"))
  if (!r.complete && r.effective !== "allow")
    lines.push(t(r.effective === "never" ? "apps.rules.neverGap" : "apps.rules.askGap"))
  return { label: t(ACTS[r.act].label), lines }
}

export function shownRule(r: AppRule): AppRule["effective"] {
  return r.level !== "" && r.choices.includes(r.level) ? r.level : r.effective
}

export function rulesLine(rules: readonly AppRule[]): string {
  const level = (act: AppRule["act"]) => rules.find((r) => r.act === act)?.effective
  if (level("open") === "never") return t("apps.rules.line.closed")
  const pay = level("pay")
  if (pay === "never") return t("apps.rules.line.payNever")
  return t(pay === "allow" ? "apps.rules.line.payAllow" : "apps.rules.line.payAsk")
}

const PERMISSION_GROUPS: readonly (readonly [RegExp, Group])[] = [
  [/CAMERA$/, "camera"],
  [/RECORD_AUDIO$/, "mic"],
  [/_LOCATION$/, "location"],
  [/_CONTACTS$|GET_ACCOUNTS$/, "contacts"],
  [/_CALENDAR$/, "calendar"],
  [/_SMS$|RECEIVE_MMS$|RECEIVE_WAP_PUSH$/, "sms"],
  [/CALL_PHONE$|READ_PHONE|ANSWER_PHONE|_CALL_LOG$/, "phone"],
  [/READ_MEDIA_|_EXTERNAL_STORAGE$/, "files"],
  [/POST_NOTIFICATIONS$/, "notifications"],
  [/BLUETOOTH_|NEARBY_WIFI/, "nearby"],
  [/ACTIVITY_RECOGNITION$/, "activity"],
  [/BODY_SENSORS/, "sensors"],
]

export function askedGroups(asked: readonly string[]): Group[] {
  return PERMISSION_GROUPS.filter(([re]) => asked.some((p) => re.test(p))).map(([, g]) => g)
}

export function asksBackground(asked: readonly string[]): boolean {
  return asked.some((p) => p.endsWith("ACCESS_BACKGROUND_LOCATION"))
}

/** What a file asks for that the app on the phone did not, in words. */
export function newPermissions(asked: readonly string[], had: readonly string[]): string[] {
  return askedGroups(asked)
    .filter((g) => !had.includes(g))
    .map((g) => t(`apps.permission.${g}`))
}

const VERDICTS: Record<AppFile["verdict"], ApkVerdict> = {
  new: "new",
  update: "replace",
  same: "replace",
  older: "older",
  "other-signer": "signer",
  "other-app": "package",
  incompatible: "unfit",
  unreadable: "unreadable",
}

export function verdictOf(f: Pick<AppFile, "verdict">): ApkVerdict {
  return Object.hasOwn(VERDICTS, f.verdict) ? VERDICTS[f.verdict] : "unreadable"
}

export function fingerprint(signers: readonly string[]): string | undefined {
  const hex = signers[0]?.replace(/[^0-9a-fA-F]/g, "").toUpperCase()
  return hex ? [hex.slice(0, 4), hex.slice(4, 8), hex.slice(8, 12)].filter(Boolean).join(" ") : undefined
}

export function uploadError(err: unknown): string {
  switch (err instanceof ApiError ? err.status : undefined) {
    case 403:
      return t("apps.file.error.right")
    case 409:
      return t("apps.file.error.phoneOff")
    case 422:
      return t("apps.file.error.bad")
    case 503:
      return t("apps.file.error.busy")
    default:
      return t("apps.file.error.other")
  }
}

export const errorText = (err: unknown): string => (isRight(err) ? t("apps.error.right") : told(err))

export const isRight = (err: unknown): boolean => err instanceof ApiError && err.status === 403
export const isGone = (err: unknown): boolean => err instanceof ApiError && (err.status === 404 || err.status === 422)

const EVENTS: Record<AppEvent["action"], MessageKey> = {
  used: "apps.event.used",
  opened: "apps.event.opened",
  stopped: "apps.event.stopped",
  "data-cleared": "apps.event.dataCleared",
  "cache-cleared": "apps.event.cacheCleared",
  removed: "apps.event.removed",
  installed: "apps.event.installed",
  updated: "apps.event.updated",
  "install-failed": "apps.event.installFailed",
  copied: "apps.event.copied",
  switched: "apps.event.switched",
  permissions: "apps.event.permissions",
  rules: "apps.event.rules",
  closed: "apps.event.closed",
}

const ENDED: Partial<Record<string, MessageKey>> = {
  crash: "apps.closed.why.crash",
  missing: "apps.closed.why.missing",
  memory: "apps.closed.why.memory",
  silent: "apps.closed.why.silent",
}

export interface EventText {
  actor: "agent" | "you" | "app"
  title: string
  detail?: string
  link?: { chat: string } | { task: string }
}

export function eventText(e: AppEvent): EventText {
  const detail: string[] = []
  const actor = e.kind === "owner" ? "you" : e.kind === "popcan" ? "app" : "agent"
  if (e.kind !== "owner" && e.kind !== "popcan") detail.push(e.label || t(`apps.actor.${e.kind}`))
  if (e.startedBy) detail.push(t(STARTED[e.startedBy], { time: "none" }))
  if (e.action === "install-failed") detail.push(failText(e.code))
  else if (e.action === "closed") {
    const why = ENDED[e.code ?? ""]
    if (why) detail.push(t(why))
  } else if (e.code && (e.action === "installed" || e.action === "updated"))
    detail.push(t("apps.event.version", { version: e.code }))
  if (e.action === "used" && e.until - e.at >= 60) detail.push(t("apps.event.until", { time: clock(e.until) }))
  return {
    actor,
    title: t(Object.hasOwn(EVENTS, e.action) ? EVENTS[e.action] : "apps.event.other"),
    detail: detail.length > 0 ? detail.join(" · ") : undefined,
    link: e.chat ? { chat: e.chat } : e.task ? { task: e.task } : undefined,
  }
}

export function mergeEvents(pages: readonly (readonly AppEvent[])[]): AppEvent[] {
  const seen = new Set<string>()
  return pages.flat().filter((e) => !seen.has(e.id) && seen.add(e.id))
}

export interface HostUse {
  host: string
  count: number
  bytes: number
  blocked: boolean
}

export function hostsOf(
  flows: readonly { host: string; dst: string; reqSize: number; respSize: number; exit?: string }[],
  limit = 8,
): HostUse[] {
  const by = new Map<string, HostUse>()
  for (const f of flows) {
    const host = f.host || f.dst
    const have = by.get(host) ?? { host, count: 0, bytes: 0, blocked: false }
    have.count++
    have.bytes += Math.max(0, f.reqSize) + Math.max(0, f.respSize)
    have.blocked ||= f.exit === "block"
    by.set(host, have)
  }
  return [...by.values()].toSorted((a, b) => b.count - a.count || a.host.localeCompare(b.host)).slice(0, limit)
}

/** Installed packages that have no icon, so the list of apps leaves them out; the phone's own ones only when asked for */
export function iconless<P extends { package: string; system: boolean }>(
  packages: readonly P[],
  apps: readonly { package: string }[],
  system = false,
): P[] {
  const shown = new Set(apps.map((a) => a.package))
  return packages
    .filter((p) => (system || !p.system) && !shown.has(p.package))
    .toSorted((a, b) => a.package.localeCompare(b.package))
}

/** Reads something for every item, a few at a time, until none is left or nobody looks any more. */
export async function readAll<T, R>(
  items: readonly T[],
  atOnce: number,
  read: (item: T) => Promise<R>,
  onRead: (r: R) => void,
  here: () => boolean,
): Promise<void> {
  const left = [...items]
  const next = async (): Promise<void> => {
    const item = here() ? left.shift() : undefined
    if (item === undefined) return
    try {
      const r = await read(item)
      if (here()) onRead(r)
    } catch {
      // One that can not be read is left out.
    }
    await next()
  }
  await Promise.all(Array.from({ length: atOnce }, next))
}
