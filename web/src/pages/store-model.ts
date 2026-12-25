import type {
  StoreBlock,
  StoreFactValues,
  StoreInstallState,
  StoreLink,
  StoreNote,
  StoreRowStatus,
  StoreVersion,
} from "@popcan/ui"
import type {
  AppJob,
  AppJobs,
  AppRow,
  CatalogueBlock,
  CatalogueDataUse,
  CatalogueInfo,
  StoreApp,
  StoreEntry,
  StoreVersionState,
} from "../api/api.gen"
import { locale, type MessageKey, t } from "../i18n"
import type { Group, Level } from "../lib/app-settings"
import { bytes, shortDate } from "../lib/format"
import { appPath, failText, jobShare, jobText, lastFailure, listPath, updateStatus, type Show } from "./apps-model"
import { phonePath } from "./phone-view"

const LINK = /^\s*(https?|market):\/\//i

export function isLink(text: string): boolean {
  return LINK.test(text)
}

/** The way back to the search: a pasted link is left out, since it leads straight to a store page again. */
export function searchPath(show: Show, source: string, q: string): string {
  return listPath(show, source, isLink(q) ? "" : q)
}

export function storePath(source: string, id: string): string {
  return `/apps/store/${encodeURIComponent(source)}/${encodeURIComponent(id)}`
}

export function pictureUrl(ref: string | undefined, size: "small" | "large" = "small"): string | undefined {
  return ref ? `/api/v1/apps/pictures/${encodeURIComponent(ref)}?size=${size}` : undefined
}

export type Unavailable = NonNullable<CatalogueInfo["reason"]>

const UNAVAILABLE: Record<Unavailable, { title: MessageKey; text: MessageKey }> = {
  loading: { title: "apps.source.loading", text: "apps.source.loadingText" },
  unreachable: { title: "apps.source.unreachable", text: "apps.source.unreachableText" },
  broken: { title: "apps.source.broken", text: "apps.source.brokenText" },
  "phone-off": { title: "apps.source.phoneOff", text: "apps.source.phoneOffText" },
  off: { title: "apps.source.off", text: "apps.source.offText" },
  unsupported: { title: "apps.source.unsupported", text: "apps.source.unsupportedText" },
  "signed-out": { title: "apps.source.signedOut", text: "apps.source.signedOutText" },
  refused: { title: "apps.source.refused", text: "apps.source.refusedText" },
  "rate-limited": { title: "apps.source.limited", text: "apps.source.limitedText" },
}

export function unavailableText(reason: string, name: string): { title: string; text: string } {
  const known = Object.hasOwn(UNAVAILABLE, reason) ? UNAVAILABLE[reason as Unavailable] : UNAVAILABLE.refused
  return { title: t(known.title, { name }), text: t(known.text, { name }) }
}

const WAYS: Readonly<Record<string, { label: MessageKey; href: string }>> = {
  off: { label: "apps.source.toSwitch", href: phonePath("services") },
  "signed-out": { label: "apps.source.toAccess", href: phonePath("services") },
  "phone-off": { label: "apps.phone.title", href: phonePath() },
  unsupported: { label: "apps.source.toPhone", href: phonePath("android") },
}

/** Where the owner can do something about it. */
export function wayOut(reason: string): { label: string; href: string } | undefined {
  const way = Object.hasOwn(WAYS, reason) ? WAYS[reason] : undefined
  return way && { label: t(way.label), href: way.href }
}

export function canRetry(reason: string): boolean {
  return reason !== "loading" && wayOut(reason) === undefined
}

/** The source to look in when the address names none. */
export function firstSource(sources: readonly CatalogueInfo[]): string {
  return sources.find((s) => s.available)?.id ?? sources.find((s) => s.reason === "loading")?.id ?? sources[0]?.id ?? ""
}

export function storeContent(blocks: readonly CatalogueBlock[]): StoreBlock[] {
  const out: StoreBlock[] = []
  let items: string[] | undefined
  for (const b of blocks) {
    if (b.kind !== "item") {
      items = undefined
      out.push({ type: b.kind, text: b.text })
    } else if (items) {
      items.push(b.text)
    } else {
      items = [b.text]
      out.push({ type: "list", items })
    }
  }
  return out
}

export function suggested(app: Pick<StoreApp, "versions">) {
  return app.versions.find((v) => v.suggested) ?? app.versions[0]
}

function stateOfVersion(
  app: Pick<StoreApp, "states">,
  code: number | undefined,
): StoreVersionState["state"] | undefined {
  return app.states.find((s) => s.code === code)?.state
}

const NOT_OFFERED: Record<NonNullable<StoreApp["notInstallable"]>, MessageKey> = {
  country: "apps.store.no.country",
  device: "apps.store.no.device",
  paid: "apps.store.no.paid",
  removed: "apps.store.no.removed",
  "no-version": "apps.store.no.version",
  other: "apps.store.no.other",
}

function whyNot(app: StoreApp, state: StoreVersionState["state"] | undefined): string {
  if (app.notInstallable === "paid" && app.price?.amount) return t("apps.store.no.paidFor", { price: app.price.amount })
  if (app.notInstallable && Object.hasOwn(NOT_OFFERED, app.notInstallable)) return t(NOT_OFFERED[app.notInstallable])
  return t(state === "unfit" ? "apps.store.no.device" : "apps.store.no.version")
}

const SETTLES_S = 30

export function jobOf(jobs: AppJobs | undefined, pkg: string): AppJob | undefined {
  return jobs?.active.find((j) => j.app === pkg)
}

export const MAIN = "main"
export const NEW_PROFILE = "new"

export function targetUser(value: string): number[] | undefined {
  return /^[1-9]\d{0,2}$/.test(value) ? [Number(value)] : undefined
}

/** Whether the main phone has it, and not only an Android profile. */
export function onMain(app: Pick<StoreApp, "installed">): boolean {
  return app.installed !== undefined && (!app.installed.users?.length || app.installed.users.includes(0))
}

/** Where a new version goes when only Android profiles have the app. */
export function updateUsers(app: Pick<StoreApp, "installed">): number[] | undefined {
  return app.installed && !onMain(app) ? app.installed.users : undefined
}

export function openPath(app: Pick<StoreApp, "installed" | "package">): string | undefined {
  if (!app.installed) return undefined
  const user = onMain(app) ? 0 : (app.installed.users?.[0] ?? 0)
  return appPath(user > 0 ? `${app.package}@${user}` : app.package)
}

/** What the button of a store page says. */
export function storeState(app: StoreApp, jobs: AppJobs | undefined, nowMs: number): StoreInstallState {
  const here = app.installed !== undefined
  const job = jobOf(jobs, app.package)
  if (job) {
    if (job.status === "queued" || job.status === "waiting") return { kind: "waiting", reason: jobText(job) }
    return { kind: here ? "updating" : "installing", progress: jobShare(job) }
  }
  const best = suggested(app)
  const state = stateOfVersion(app, best?.code)
  const can = app.installable && (state === "new" || state === "update")
  const last = jobs?.last.find((j) => j.app === app.package)
  if (
    can &&
    last?.status === "done" &&
    last.versionCode === best?.code &&
    nowMs / 1000 - (last.finishedAt ?? last.updatedAt) < SETTLES_S
  )
    return { kind: here ? "updating" : "installing", progress: null }
  const failed = can ? lastFailure(jobs, app.package, nowMs) : undefined
  if (failed) return { kind: "failed", reason: failText(failed.reason), installed: here }
  if (can && state === "update") return { kind: "update", version: best?.name || String(best?.code ?? "") }
  if (here && !(can && state === "new")) return { kind: "installed" }
  return can ? { kind: "not-installed" } : { kind: "unavailable", reason: whyNot(app, state) }
}

/** What came of pressing a button in a list, until the server's own lists say it. */
export type Mark =
  | { kind: "started"; job?: string }
  | { kind: "blocked"; reason: string }
  | { kind: "failed"; reason: string }

export interface Known {
  rows: readonly AppRow[]
  jobs: AppJobs | undefined
  marks: Readonly<Record<string, Mark>>
  now: number
}

export function markedStart(mark: Mark | undefined, jobs: AppJobs | undefined): StoreRowStatus | undefined {
  if (mark?.kind !== "started") return undefined
  return mark.job && jobs?.last.some((j) => j.id === mark.job)
    ? undefined
    : { kind: "waiting", reason: t("apps.job.queued") }
}

/** What the button beside an app of a store says. */
export function entryStatus(e: Pick<StoreEntry, "package" | "installed">, k: Known): StoreRowStatus {
  const rows = k.rows.filter((r) => r.package === e.package)
  const row = rows.find((r) => r.user === 0)
  const job = jobOf(k.jobs, e.package) ?? rows.find((r) => r.job)?.job
  const going = job && updateStatus(job, undefined)
  if (going?.kind === "waiting" || going?.kind === "downloading" || going?.kind === "installing") return going
  const mark = k.marks[e.package]
  const started = markedStart(mark, k.jobs)
  if (started) return started
  const update = row?.update !== undefined
  if (row && !update) return { kind: "installed" }
  if (mark?.kind === "blocked") return mark
  if (mark?.kind === "failed") return { ...mark, update }
  if (rows.length === 0 && e.installed) return { kind: "installed" }
  const failed = lastFailure(k.jobs, e.package, k.now)
  if (failed) return { kind: "failed", reason: failText(failed.reason), update }
  if (update) return { kind: "update" }
  return { kind: justEnded(k.jobs, e.package, k.now) ? "installing" : "available" }
}

function justEnded(jobs: AppJobs | undefined, pkg: string, nowMs: number): boolean {
  const last = jobs?.last.find((j) => j.app === pkg)
  return last?.status === "done" && nowMs / 1000 - (last.finishedAt ?? last.updatedAt) < SETTLES_S
}

export function entryFacts(e: StoreEntry): string[] {
  return [
    e.rating ? t("apps.row.rating", { rating: stars.format(e.rating) }) : undefined,
    e.downloads,
    e.price && !e.price.free ? e.price.amount : undefined,
    e.size ? bytes(e.size) : undefined,
    e.license,
  ].flatMap((f) => (f ? [f] : []))
}

export function otherSigner(app: StoreApp): boolean {
  return app.installed !== undefined && stateOfVersion(app, suggested(app)?.code) === "other-signer"
}

const ANDROID: Readonly<Record<number, string>> = {
  21: "5",
  22: "5.1",
  23: "6",
  24: "7",
  25: "7.1",
  26: "8",
  27: "8.1",
  28: "9",
  29: "10",
  30: "11",
  31: "12",
  32: "12.1",
  33: "13",
  34: "14",
  35: "15",
  36: "16",
}

export function androidName(sdk: number | undefined): string | undefined {
  return sdk === undefined ? undefined : ANDROID[sdk]
}

const stars = new Intl.NumberFormat(locale, { maximumFractionDigits: 1 })
const compact = new Intl.NumberFormat(locale, { notation: "compact", maximumFractionDigits: 1 })

export function storeFacts(app: StoreApp, kind: CatalogueInfo["kind"] | undefined): StoreFactValues {
  const size = app.size ?? suggested(app)?.size
  const android = androidName(suggested(app)?.minSdk)
  return {
    rating: app.ratings?.average ?? app.rating,
    ratings: app.ratings && app.ratings.count > 0 ? compact.format(app.ratings.count) : undefined,
    downloads: app.downloads || undefined,
    size: size ? bytes(size) : undefined,
    updated: app.updated ? shortDate(app.updated) : undefined,
    age: app.ageRating || undefined,
    ads: app.ads,
    purchases: kind !== "play" || app.inAppPurchases === undefined ? undefined : app.inAppPurchases !== "",
    licence: app.license || undefined,
    since: app.added ? shortDate(app.added) : undefined,
    android: android ? t("apps.store.android", { version: android }) : undefined,
  }
}

export function ratingBars(app: Pick<StoreApp, "ratings">): number[] | undefined {
  return app.ratings && app.ratings.stars.length === 5 && app.ratings.stars.some((n) => n > 0)
    ? app.ratings.stars.toReversed()
    : undefined
}

export function storeVersions(app: StoreApp): StoreVersion[] {
  const best = suggested(app)?.code
  return app.versions.map((v) => {
    const state = stateOfVersion(app, v.code)
    const base = {
      id: String(v.code),
      version: v.beta ? t("apps.store.beta", { version: v.name || String(v.code) }) : v.name || String(v.code),
      date: v.added ? shortDate(v.added) : undefined,
      size: v.size ? bytes(v.size) : undefined,
    }
    if (state === "installed" || state === "older") return { ...base, state }
    if (state === "other-signer") return { ...base, state: "available", reason: t("apps.job.failed.otherSigner") }
    if (state !== "new" && state !== "update")
      return { ...base, state: "available", reason: t("apps.job.failed.incompatible") }
    return { ...base, state: v.code === best && app.installable ? "newest" : "available" }
  })
}

export function storeNotes(app: Pick<StoreApp, "antiFeatures">): StoreNote[] {
  return app.antiFeatures.map((a) => ({ id: a.id, title: a.name || a.id, description: a.reason || undefined }))
}

function hostOf(href: string): string | undefined {
  try {
    return new URL(href).host.replace(/^www\./, "")
  } catch {
    return undefined
  }
}

export function storeLinks(app: Pick<StoreApp, "links" | "by">): StoreLink[] {
  const kinds = ["website", "privacy", "source", "issues", "changelog", "donate"] as const
  const links = kinds.flatMap((kind): StoreLink[] => {
    const href = app.links[kind] || (kind === "website" ? app.by.website : undefined)
    return href ? [{ kind, href, description: hostOf(href) }] : []
  })
  return app.by.email ? [...links, { kind: "email", href: `mailto:${app.by.email}`, description: app.by.email }] : links
}

const DATA_KINDS: readonly { kind: CatalogueDataUse["kind"]; label: MessageKey }[] = [
  { kind: "shared", label: "apps.store.data.shared" },
  { kind: "collected", label: "apps.store.data.collected" },
  { kind: "security", label: "apps.store.data.security" },
]

export function dataRows(uses: readonly CatalogueDataUse[]): { id: string; label: string; value: string }[] {
  return DATA_KINDS.flatMap(({ kind, label }) => {
    const names = uses
      .filter((u) => u.kind === kind)
      .map((u) => (u.purpose ? t("apps.store.data.for", { name: u.name, purpose: u.purpose }) : u.name))
    if (names.length > 0) return [{ id: kind, label: t(label), value: names.join(", ") }]
    return kind === "security" ? [] : [{ id: kind, label: t(label), value: t("apps.store.data.nothing") }]
  })
}

export interface Grants {
  all: boolean
  exclude: readonly Group[]
}

const USE_ONLY: ReadonlySet<Group> = new Set(["camera", "mic"])

export function levelsOf(group: Group, background: boolean): Level[] {
  if (USE_ONLY.has(group) || (group === "location" && !background)) return ["use", "ask", "deny"]
  return group === "location" ? ["allow", "use", "ask", "deny"] : ["allow", "ask", "deny"]
}

/** What a new app gets when the owner chooses nothing. */
export function startLevel(group: Group, background: boolean, grants: Grants): Level {
  return grants.all && !grants.exclude.includes(group) ? (levelsOf(group, background)[0] ?? "ask") : "ask"
}

export interface Recent {
  source: string
  id: string
  name: string
  summary?: string
  icon?: string
}

const RECENT_KEY = "popcan.apps.looked"
const MAX_RECENT = 6

function isRecent(v: unknown): v is Recent {
  if (typeof v !== "object" || v === null) return false
  const r = v as Record<string, unknown>
  return (
    typeof r["source"] === "string" &&
    typeof r["id"] === "string" &&
    typeof r["name"] === "string" &&
    (r["summary"] === undefined || typeof r["summary"] === "string") &&
    (r["icon"] === undefined || typeof r["icon"] === "string")
  )
}

export function readRecent(raw: string | null): Recent[] {
  try {
    const v: unknown = JSON.parse(raw ?? "[]")
    return Array.isArray(v) ? v.filter(isRecent).slice(0, MAX_RECENT) : []
  } catch {
    return []
  }
}

export function addRecent(list: readonly Recent[], r: Recent): Recent[] {
  return [r, ...list.filter((x) => x.source !== r.source || x.id !== r.id)].slice(0, MAX_RECENT)
}

export function recents(): Recent[] {
  try {
    return readRecent(localStorage.getItem(RECENT_KEY))
  } catch {
    return []
  }
}

export function remember(r: Recent): void {
  try {
    localStorage.setItem(RECENT_KEY, JSON.stringify(addRecent(recents(), r)))
  } catch {
    // The list is only a help; private windows have no storage.
  }
}

const SOURCE_ERRORS: Readonly<Record<string, MessageKey>> = {
  bad_index: "apps.updates.source.badIndex",
  timeout: "apps.updates.source.timeout",
  unavailable: "apps.updates.source.unavailable",
}

export function sourceError(code: string | undefined): string | undefined {
  if (!code) return undefined
  return t(Object.hasOwn(SOURCE_ERRORS, code) ? (SOURCE_ERRORS[code] as MessageKey) : "apps.updates.source.failed")
}
