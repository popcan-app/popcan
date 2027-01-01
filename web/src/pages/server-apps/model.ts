import type { Status } from "@popcan/ui"
import type {
  AddressAppsNow,
  ServerApp,
  ServerAppChange,
  ServerAppCheck,
  ServerAppFiles,
  ServerAppLine,
  ServerAppPart,
  ServerAppPlace,
  ServerAppSecret,
  ServerAppVersion,
  ServerAppWeb,
  ServerAppWish,
  ServerJob,
} from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { has, t, type MessageKey } from "../../i18n"
import { bytes } from "../../lib/format"
import { hasMoved, isOff } from "../machines/move-model"
import { hard, listed, problemText } from "../machines/model"
import type { Phase } from "../machines/progress"
import type { Part as AppPart } from "./paths"

export const MB = 1 << 20
export const MIN_MB = 8
export const OVERRIDE = "compose.override.yaml"

const NAME = /^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$/
export const nameFits = (name: string) => NAME.test(name)

const camel = (code: string) => code.replaceAll(/-([a-z])/g, (_, c: string) => c.toUpperCase())

function keyOr(key: string, other: MessageKey): MessageKey {
  return has(key) ? key : other
}

const lastOf = (path: string) => path.split(".").at(-1) ?? ""

export function lineText(l: ServerAppLine): string {
  const other = l.answer === "refused" ? "serverapps.line.other" : "serverapps.line.otherNote"
  return t(keyOr(`serverapps.line.${camel(l.code)}`, other), { name: l.detail || lastOf(l.path) || l.service })
}

export const linesOf = (c: Pick<ServerAppCheck, "lines">, answer: string) => c.lines.filter((l) => l.answer === answer)

/** The file does not say how the app is called. */
export const asksName = (c: ServerAppCheck) =>
  c.lines.some((l) => l.answer === "refused" && l.code === "missing" && l.detail === "name" && l.path === "") && !c.app

/** What has to be mended in the file itself. */
export const faultsOf = (c: ServerAppCheck) =>
  linesOf(c, "refused").filter((l) => !(asksName(c) && l.code === "missing" && l.detail === "name" && l.path === ""))

export function wishText(w: ServerAppWish): string {
  const name = w.subject
  switch (w.code) {
    case "shared-folder":
      return t(w.write ? "serverapps.wish.sharedWrite" : "serverapps.wish.sharedRead", { name })
    case "all-shared":
      return t(w.write ? "serverapps.wish.allWrite" : "serverapps.wish.allRead")
    case "outside":
      return t("serverapps.wish.outside")
    case "app-sign-in":
      return t("serverapps.wish.appSignIn")
    case "other-app":
      return t("serverapps.wish.otherApp", { name })
    case "own-bucket":
      return t("serverapps.wish.ownBucket", { name })
    case "held-secret":
      return t("serverapps.wish.heldSecret", { name })
    default:
      return t("serverapps.wish.openPath", { name })
  }
}

const size = (value: string) => (/^\d+$/.test(value) && value !== "0" ? bytes(Number(value)) : value)

/** What an app may do from now on, in the words of a new app's wishes. */
const GROWN: Readonly<Record<string, string>> = {
  "shared-folder": "shared-folder",
  "all-shared": "all-shared",
  outside: "outside",
  "sign-in": "app-sign-in",
  "open-path": "open-path",
  "other-app": "other-app",
  secret: "held-secret",
}

export function changeText(c: ServerAppChange): string {
  const grown = GROWN[c.what]
  if (grown && c.weight === "more" && c.new !== "")
    return wishText({ code: grown, service: c.service, subject: c.subject, write: c.new === "write" })
  const what = `serverapps.change.${camel(c.what)}`
  const memory = c.what === "memory"
  return t(keyOr(what, "serverapps.change.behaviour"), {
    name: c.what === "protection" ? c.service : c.subject || c.service,
    before: memory ? size(c.old) : c.old,
    after: memory ? size(c.new) : c.new,
  })
}

/** Such a change happens only after the owner's tick. */
export const needsTick = (c: ServerAppChange) => c.weight === "more" || c.weight === "risk"

/** Why an app or its last job is not well. */
export function whyText(code: string, missing = 0, server = "", kind?: ServerJob["kind"]): string {
  if (kind === "putaway" && code === "copy") return t("serverapps.why.awayCopy")
  if (kind === "putaway" && code === "disk") return t("serverapps.why.awayRoom")
  if (code === "copy" && kind === "copy") return t("serverapps.why.noCopy")
  if (code === "away" && server !== "") return t("serverapps.why.awayOn", { name: server })
  if (code === "memory" && missing > 0) return t("serverapps.why.memoryMissing", { missing: bytes(missing) })
  return t(keyOr(`serverapps.why.${camel(code)}`, "serverapps.why.other"))
}

/** The panel's words for what the server refuses. */
export function refusal(e: unknown): string | undefined {
  const key = `serverapps.error.${camel(codeOf(e) ?? "")}`
  return has(key) ? t(key) : undefined
}

const DOTS: Readonly<Record<ServerApp["state"], Status>> = {
  draft: "off",
  installing: "busy",
  starting: "busy",
  running: "ok",
  stopped: "off",
  failing: "error",
  updating: "busy",
  removed: "off",
}

type Seen = Pick<ServerApp, "state" | "code" | "asks" | "job">

export const works = (job: ServerJob | undefined): job is ServerJob => job?.status === "running"

const KINDS = {
  change: "change",
  move: "move",
  reclaim: "move",
  update: "versions",
  copy: "copies",
  restore: "copies",
} as const satisfies Partial<Record<ServerJob["kind"], AppPart>>

/** The page from which a job that did not work is tried again. */
export const pageOf = (job: Pick<ServerJob, "kind">): AppPart | undefined =>
  Object.hasOwn(KINDS, job.kind) ? KINDS[job.kind as keyof typeof KINDS] : undefined

/** The disk of an app is not connected or cannot be used, so nothing of it can be started, read or deleted. */
export const isDiskAway = (a: { code?: string }) => a.code === "disk-away" || a.code === "disk-trouble"

export function stateText(a: Seen): string {
  if (works(a.job)) return t(`serverapps.working.${a.job.kind}`)
  if (a.asks && a.state === "draft") return t("serverapps.asks.row")
  if (isDiskAway(a) && a.state !== "removed")
    return t(a.code === "disk-away" ? "serverapps.state.diskAway" : "serverapps.state.diskTrouble")
  return t(`serverapps.state.${a.code === "away" ? "failing" : a.state}`)
}

export const stateDot = (a: Seen): Status =>
  works(a.job)
    ? "busy"
    : a.code === "away" || (isDiskAway(a) && a.state !== "removed") || (a.asks && a.state === "draft")
      ? "warn"
      : DOTS[a.state]

export const partMemory = (p: Pick<ServerAppPart, "memory" | "memoryFrom">): string =>
  t(p.memoryFrom === "default" ? "serverapps.review.partMemoryGuess" : "serverapps.review.partMemory", {
    memory: bytes(p.memory),
  })

const ON: ReadonlySet<ServerApp["state"]> = new Set(["running", "starting", "failing"])

export const canOpen = (a: Pick<ServerApp, "state" | "address">) => a.state === "running" && a.address !== ""

/** Popcan's sign-in is the only one of such an app. */
export const noAccounts = (a: Partial<Pick<ServerApp, "noAccounts">> | undefined): boolean => a?.noAccounts === true

/** The pages of an app that do not answer while others do, or while nothing else is known of it. */
export const silentPages = (a: Pick<ServerApp, "state" | "code" | "pages">): string[] =>
  a.state === "failing" && a.code === "unhealthy" ? a.pages.filter((p) => !p.up).map((p) => p.title) : []

/** Where a press on Open leads: the first page of the app. */
export const opensAt = (a: Pick<ServerApp, "address" | "opens">) => a.opens || a.address

export type Remedy =
  | "memory"
  | "secure"
  | "address"
  | "password"
  | "switch"
  | "look"
  | "file"
  | "page"
  | "start"
  | "putaway"
  | "again"

const REMEDIES: Readonly<Record<string, Remedy | "none">> = {
  memory: "memory",
  "memory-limit": "memory",
  secure: "secure",
  address: "address",
  value: "password",
  engine: "switch",
  away: "look",
  unreadable: "file",
  lost: "none",
  broken: "none",
}

/** The one thing to do about trouble. */
export function remedyOf(
  code: string,
  app: Pick<ServerApp, "state"> & { plan: string },
  failed: Pick<ServerJob, "kind"> | undefined,
): Remedy | undefined {
  const known = REMEDIES[code]
  if (known === "none" || app.state === "removed") return undefined
  if (failed?.kind === "putaway") return "putaway"
  if (known && (known !== "password" || app.plan !== "")) return known
  if (failed && pageOf(failed) && (failed.kind !== "change" || app.state === "running")) return "page"
  if (app.plan === "" || failed?.kind === "stop" || failed?.kind === "remove") return undefined
  return isFault(code) ? "again" : "start"
}

/** Trouble that most likely lies in the app itself, or that nobody knows more about. */
const isFault = (code: string) => code === "ended" || code === "unhealthy" || !has(`serverapps.why.${camel(code)}`)

/** Whether another app is the better way out: this one does not run, and nothing the owner did is the reason. */
export function replaceable(
  code: string,
  app: Pick<ServerApp, "state">,
  failed: Pick<ServerJob, "kind"> | undefined,
): boolean {
  const over =
    failed?.kind === "putaway" ||
    failed?.kind === "stop" ||
    failed?.kind === "remove" ||
    (failed && pageOf(failed) !== undefined)
  return (isFault(code) || code === "value") && !over && app.state !== "running" && app.state !== "removed"
}

/** Passwords only the owner can give: those the file asks for, and those that were there and are gone. */
export const askedOf = (secrets: readonly ServerAppSecret[]) =>
  secrets.filter((s) => !s.given && (s.ask !== "" || s.gone === true))

export const askText = (s: ServerAppSecret) => s.ask || t("serverapps.app.password", { name: s.name })

const AT_HOME = /^http:\/\/\d+\.\d+\.\d+\.\d+(?:[:/]|$)/

const isKnown = (a: ServerApp) => a.page && !a.first && (a.state === "running" || a.state === "stopped")

/** Whether the advice about the router goes with this first Open: at home, and before any other app was opened. */
export function advises(app: ServerApp, apps: readonly ServerApp[]): boolean {
  return AT_HOME.test(opensAt(app)) && !apps.some((a) => a.id !== app.id && isKnown(a))
}

/** Where the page of an app that is installed now opens, or why nowhere. */
export function opensText(at: AddressAppsNow): string {
  if (at.way === "ports" && at.example) return t("settings.address.apps.ports", { address: at.example })
  if (at.way === "here") return t("settings.address.apps.here")
  if (at.way === "own" || at.way === "cloudflare") return t("settings.address.apps.named", { below: at.below ?? "" })
  if (at.problems.includes("public")) return t("settings.address.apps.problem.public")
  return at.used ? t("settings.address.apps.portsUsed", { used: String(at.used) }) : t("settings.address.apps.off")
}

/** Where files of an app lie that no copy has. */
export const sharedText = (shared: readonly string[]): string =>
  shared.includes(".") ? t("serverapps.shared.all") : t("serverapps.shared.some", { names: listed(shared) })

/** An app whose data is still to come from a copy. Nothing starts it but the owner's word. */
export const lacksData = (a: { code?: string }) => a.code === "no-data"

/** An app whose server is gone for good. Its copy is what is left, unless it can start where it was before. */
export const isLost = (a: { code?: string; state: string; back?: unknown }) =>
  a.code === "lost" && a.state !== "removed" && !a.back

/** What can be done with the app itself now. Without a plan there is nothing to start: its file is looked at again. */
export function doable(a: Pick<ServerApp, "state" | "job"> & { plan: string; code?: string }) {
  const free = !works(a.job) && !lacksData(a)
  const here = free && !isDiskAway(a)
  const installed = a.plan !== ""
  return {
    start: here && installed && (a.state === "stopped" || a.state === "failing"),
    again: here && !installed && (a.state === "stopped" || a.state === "failing"),
    stop: free && ON.has(a.state),
    restart: here && installed && ON.has(a.state),
  }
}

const UNDOABLE: ReadonlySet<string> = new Set(["check", "pull", "prepare", "stop", "start", "switch"])

export function canCancel(job: ServerJob): boolean {
  if (!works(job) || job.stopping) return false
  if (job.kind === "start") return true
  if (job.kind === "putaway") return PUTAWAY_UNDOES.has(job.step)
  if (job.kind === "install" || job.kind === "change") return UNDOABLE.has(job.step)
  return CARRIES.has(job.kind) && job.kind !== "reclaim" && !hasMoved(job.step)
}

const PUTAWAY_UNDOES: ReadonlySet<string> = new Set(["check", "warm", "copy", "prove", "switch"])

/** The kinds that carry or copy data and are said in phases, not in steps. */
const CARRIES: ReadonlySet<ServerJob["kind"]> = new Set(["copy", "restore", "update", "downgrade", "move", "reclaim"])

const STEPS = ["check", "pull", "prepare", "stop", "start", "switch", "sweep", "remove"] as const

const ARRANGES = ["account", "signin", "people", "settings"] as const

export function phasesOf(job: ServerJob, to: string): Phase[] {
  const again: Phase = { label: t("serverapps.phase.again"), steps: ["switch", "confirm", "sweep"] }
  const start: Phase = { label: t("serverapps.phase.start"), steps: ["start"] }
  const bring: Phase = { label: t("serverapps.phase.bring"), steps: ["bring"], counts: true }
  switch (job.kind) {
    case "install":
      return [
        { label: t("serverapps.phase.download"), steps: ["check", "pull"], counts: true },
        { label: t("serverapps.phase.prepare"), steps: ["prepare", "stop"] },
        { label: t("serverapps.phase.startFirst"), steps: ["start", "switch", "sweep"] },
      ]
    case "copy":
      return [{ label: t("serverapps.phase.save"), steps: ["check", "copy", "sweep"], counts: true }]
    case "putaway":
      return [
        { label: t("serverapps.away.check"), steps: ["check"] },
        { label: t("serverapps.phase.warm"), steps: ["warm"], counts: true },
        { label: t("serverapps.phase.closeCopy"), steps: ["copy"], counts: true },
        { label: t("serverapps.away.compare"), steps: ["prove"], counts: true },
        { label: t("serverapps.away.folder"), steps: ["switch", "remove", "sweep"] },
      ]
    case "restore":
      return [
        { label: t("serverapps.phase.look"), steps: ["check", "pull"] },
        bring,
        { label: t("serverapps.phase.close"), steps: ["stop", "copy"] },
        { label: t("serverapps.phase.place"), steps: ["swap"] },
        start,
        again,
      ]
    case "update":
      return [
        { label: t("serverapps.phase.new"), steps: ["check", "pull"], counts: true },
        { label: t("serverapps.phase.warm"), steps: ["warm", "prepare"], counts: true },
        { label: t("serverapps.phase.closeCopy"), steps: ["stop", "copy"], counts: true },
        { label: t("serverapps.phase.startNew"), steps: ["start"] },
        again,
      ]
    case "downgrade":
      return [
        { label: t("serverapps.phase.old"), steps: ["check", "pull"], counts: true },
        bring,
        { label: t("serverapps.phase.close"), steps: ["stop"] },
        { label: t("serverapps.phase.place"), steps: ["swap"] },
        start,
        again,
      ]
    case "move":
      return [
        { label: t("serverapps.phase.ready", { name: to }), steps: ["check", "pull", "prepare"] },
        { label: t("serverapps.phase.warm"), steps: ["warm"], counts: true },
        { label: t("serverapps.phase.closeCopy"), steps: ["stop", "last", "compare"], counts: true },
        { label: t("serverapps.phase.startOn", { name: to }), steps: ["trial"] },
        again,
      ]
    case "arrange":
      return ARRANGES.map((step) => ({ label: t(`serverapps.arrange.${step}`), steps: [step] }))
    case "reclaim":
      return [
        { label: t("serverapps.phase.ready", { name: to }), steps: ["check", "prepare"] },
        { label: t("serverapps.phase.startOn", { name: to }), steps: ["start"] },
        again,
      ]
    default:
      return STEPS.map((step) => ({ label: t(`serverapps.step.${step}`), steps: [step], counts: step === "pull" }))
  }
}

/** Which of the phases of a job it is at, from 1. */
export function placeIn(phases: readonly Phase[], job: Pick<ServerJob, "step" | "steps">) {
  const shown = phases.filter((p) => p.steps.some((s) => job.steps.includes(s)))
  return { step: shown.findIndex((p) => p.steps.includes(job.step)) + 1, steps: shown.length }
}

/** What people of the app notice of a job, when it carries data. */
export function openText(job: ServerJob): string | undefined {
  if (job.kind === "putaway") return t(canCancel(job) ? "serverapps.away.safe" : "serverapps.away.leaving")
  if (job.kind === "copy" || !CARRIES.has(job.kind)) return undefined
  if (job.code === "turn") return t("serverapps.job.open")
  const closed = isOff(job.step) || job.step === "copy" || job.step === "swap" || job.kind === "reclaim"
  return t(closed ? "serverapps.job.closed" : "serverapps.job.open")
}

/** What a job that runs waits for, or why it goes back. */
export function waitsText(job: ServerJob): string | undefined {
  if (job.code === "") return undefined
  if (job.kind === "move" && job.code === "away")
    return t(hasMoved(job.step) ? "serverapps.why.waitsMoved" : "serverapps.why.waitsMove")
  return whyText(job.code)
}

/** The version in the name of a program: what stands after the last colon of its last part. */
export function tagOf(image: string): string {
  const last = image.split("/").at(-1) ?? ""
  return last.includes(":") ? (last.split("@")[0]?.split(":").at(-1) ?? "") : ""
}

export function versionText(v: ServerAppVersion): string {
  if (v.code) return t(v.code === "away" ? "serverapps.version.away" : "serverapps.version.refused")
  if (v.tag === "") return t("serverapps.version.nothing")
  if (v.person) return t("serverapps.version.person")
  if (v.kind === "same" || tagOf(v.image) === v.tag) return t("serverapps.version.same")
  return t(v.kind === "big" ? "serverapps.version.big" : "serverapps.version.small", {
    before: tagOf(v.image) || v.image,
    after: v.tag,
  })
}

export type Room = "fits" | "full" | "none" | "unknown"

/** The server says 0 bytes when it does not know and 1 when nothing is left. */
export function roomFor(need: number, free: number): Room {
  if (free <= 0) return "unknown"
  if (free === 1) return "none"
  return need > free ? "full" : "fits"
}

export function placeText({ problems, room }: ServerAppPlace): string {
  if (problems.length === 0)
    return room.disk > 1
      ? t("serverapps.place.room", { memory: bytes(room.memory), disk: bytes(room.disk) })
      : t("serverapps.place.roomMemory", { memory: bytes(room.memory) })
  return problems
    .map((p) => {
      const need = bytes(p.need ?? 0)
      const have = bytes(p.have ?? 0)
      if (p.code === "memory")
        return p.have === 1 ? t("serverapps.place.memoryNone", { need }) : t("serverapps.place.memory", { need, have })
      return p.code === "disk" ? t("serverapps.place.disk", { need, have }) : problemText(p)
    })
    .join(". ")
}

/** Where a new app goes unless the owner says otherwise: beside Popcan, or else to the first server it fits on. */
export function firstPlace(places: readonly ServerAppPlace[]): string {
  const fits = places.filter((p) => !hard(p.problems))
  return (fits.find((p) => p.main) ?? fits[0] ?? places.find((p) => p.main))?.machine ?? ""
}

type Json = Record<string, unknown>

const isJson = (v: unknown): v is Json => typeof v === "object" && v !== null && !Array.isArray(v)
const inside = (v: Json, key: string): Json => (isJson(v[key]) ? v[key] : {})

/** The owner's own changes, when the panel wrote them and can write them again. */
export function readOverride(text: string | undefined): Json | undefined {
  if (!text?.trim()) return {}
  try {
    const read: unknown = JSON.parse(text)
    return isJson(read) ? read : undefined
  } catch {
    return undefined
  }
}

const written = (value: Json) => (Object.keys(value).length > 0 ? `${JSON.stringify(value, null, 2)}\n` : "")

export function withName(text: string | undefined, name: string): string | undefined {
  const own = readOverride(text)
  return own && written({ ...own, name })
}

export interface Page {
  service: string
  port: number
  name: string
  outside: boolean
  signin: "popcan" | "app"
}

export interface Wanted {
  /** Bytes by part */
  memory: Readonly<Record<string, number>>
  page?: Page
}

/** Writes memory and page into the changes of the owner. JSON is YAML too, so the server reads it like any other file. */
export function withSettings(text: string | undefined, want: Wanted): string | undefined {
  const own = readOverride(text)
  if (!own) return undefined
  const next: Json = { ...own }
  const parts = Object.entries(want.memory)
  if (parts.length > 0) {
    const services: Json = { ...inside(own, "services") }
    for (const [name, most] of parts) {
      const service = inside(services, name)
      const deploy = inside(service, "deploy")
      const resources = inside(deploy, "resources")
      const limits = { ...inside(resources, "limits"), memory: `${most}b` }
      services[name] = { ...service, mem_limit: `${most}b`, deploy: { ...deploy, resources: { ...resources, limits } } }
    }
    next["services"] = services
  }
  if (want.page) {
    const block = inside(own, "x-popcan")
    next["x-popcan"] = { version: 1, ...block, web: { ...inside(block, "web"), ...want.page } }
  }
  return written(next)
}

export interface SettingsForm {
  /** Megabytes by part, as they are typed */
  memory: Record<string, string>
  page: boolean
  service: string
  port: string
  name: string
  outside: boolean
  popcan: boolean
}

export function formOf(app: string, parts: readonly ServerAppPart[], web: ServerAppWeb | undefined): SettingsForm {
  const first = parts.find((p) => p.ports.some((q) => q.protocol === "tcp")) ?? parts[0]
  const port = web?.port ?? first?.ports.find((q) => q.protocol === "tcp")?.first
  return {
    memory: Object.fromEntries(parts.map((p) => [p.name, String(Math.round(p.memory / MB))])),
    page: web !== undefined,
    service: web?.service ?? first?.name ?? "",
    port: port ? String(port) : "",
    name: web?.name || app,
    outside: web?.outside ?? false,
    popcan: web?.signIn !== "app",
  }
}

const whole = (text: string) => (/^\d{1,9}$/.test(text.trim()) ? Number(text) : 0)

export const memoryFits = (text: string) => whole(text) >= MIN_MB
export const portFits = (text: string) => whole(text) >= 1 && whole(text) <= 65535

/** What the form changes, or nothing while it cannot be used. */
export function wantedOf(form: SettingsForm, before: SettingsForm): Wanted | undefined {
  const memory: Record<string, number> = {}
  for (const [name, text] of Object.entries(form.memory)) {
    if (text === before.memory[name]) continue
    if (!memoryFits(text)) return undefined
    memory[name] = whole(text) * MB
  }
  if (!form.page) return { memory }
  if (!portFits(form.port) || !nameFits(form.name)) return undefined
  const page: Page = {
    service: form.service,
    port: whole(form.port),
    name: form.name,
    outside: form.outside,
    signin: form.popcan ? "popcan" : "app",
  }
  const same = (["page", "service", "port", "name", "outside", "popcan"] as const).every((k) => form[k] === before[k])
  return same ? { memory } : { memory, page }
}

const answered = (f: ServerAppFiles) =>
  JSON.stringify(Object.entries(f.answers ?? {}).toSorted(([a], [b]) => a.localeCompare(b)))

export const sameFiles = (a: ServerAppFiles, b: ServerAppFiles) =>
  a.compose === b.compose && (a.override ?? "") === (b.override ?? "") && answered(a) === answered(b)

/** A removed app whose data is still here. One that comes back stands among the others. */
const isKept = (a: ServerApp) => a.state === "removed" && !works(a.job)

export function byState(apps: readonly ServerApp[]) {
  const named = apps.toSorted((a, b) => a.title.localeCompare(b.title))
  return {
    waiting: named.filter((a) => a.state === "draft"),
    here: named.filter((a) => a.state !== "draft" && !isKept(a)),
    removed: named.filter(isKept),
  }
}
