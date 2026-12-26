import type { Status } from "@popcan/ui"
import type {
  ServerApp,
  ServerAppChange,
  ServerAppCheck,
  ServerAppFiles,
  ServerAppLine,
  ServerAppPart,
  ServerAppPlace,
  ServerAppWeb,
  ServerAppWish,
  ServerJob,
} from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { has, t, type MessageKey } from "../../i18n"
import { errorText } from "../../lib/act"
import { bytes } from "../../lib/format"
import { hard, problemText } from "../machines/model"

export const MB = 1 << 20
export const MIN_MB = 8
export const MAX_FILE = 256 * 1024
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

/** Why an app or its last job is not well. */
export function whyText(code: string, missing = 0, server = ""): string {
  if (code === "away" && server !== "") return t("serverapps.why.awayOn", { name: server })
  if (code === "memory" && missing > 0) return t("serverapps.why.memoryMissing", { missing: bytes(missing) })
  return t(keyOr(`serverapps.why.${camel(code)}`, "serverapps.why.other"))
}

export function saidError(e: unknown): string {
  const code = codeOf(e)
  return code && has(`serverapps.error.${code}`) ? t(keyOr(`serverapps.error.${code}`, "app.error")) : errorText(e)
}

const DOTS: Readonly<Record<ServerApp["state"], Status>> = {
  draft: "off",
  installing: "busy",
  starting: "busy",
  running: "ok",
  stopped: "off",
  failing: "error",
  removed: "off",
}

type Seen = Pick<ServerApp, "state" | "code" | "asks" | "job">

export const works = (job: ServerJob | undefined): job is ServerJob => job?.status === "running"

const WORDED = ["install", "change", "start", "stop", "restart", "remove"] as const

type Worded = (typeof WORDED)[number]

/** The kinds that have words. Any other is said as a change. */
export const kindOf = (job: Pick<ServerJob, "kind">): Worded =>
  (WORDED as readonly string[]).includes(job.kind) ? (job.kind as Worded) : "change"

export function stateText(a: Seen): string {
  if (works(a.job)) return t(`serverapps.working.${kindOf(a.job)}`)
  if (a.asks && a.state === "draft") return t("serverapps.asks.row")
  return t(`serverapps.state.${a.code === "away" ? "failing" : a.state}`)
}

export const stateDot = (a: Seen): Status =>
  works(a.job) ? "busy" : a.code === "away" || (a.asks && a.state === "draft") ? "warn" : DOTS[a.state]

export const partMemory = (p: Pick<ServerAppPart, "memory" | "memoryFrom">): string =>
  t(p.memoryFrom === "default" ? "serverapps.review.partMemoryGuess" : "serverapps.review.partMemory", {
    memory: bytes(p.memory),
  })

const ON: ReadonlySet<ServerApp["state"]> = new Set(["running", "starting", "failing"])

export const canOpen = (a: Pick<ServerApp, "state" | "address">) => a.state === "running" && a.address !== ""

/** What can be done with the app itself now. Without a plan there is nothing to start: its file is looked at again. */
export function doable(a: Pick<ServerApp, "state" | "job"> & { plan: string }) {
  const free = !works(a.job)
  const installed = a.plan !== ""
  return {
    start: free && installed && (a.state === "stopped" || a.state === "failing"),
    again: free && !installed && (a.state === "stopped" || a.state === "failing"),
    stop: free && ON.has(a.state),
    restart: free && installed && ON.has(a.state),
  }
}

const UNDOABLE: ReadonlySet<string> = new Set(["check", "pull", "prepare", "stop", "start", "switch"])

export const canCancel = (job: ServerJob) =>
  works(job) &&
  !job.stopping &&
  (job.kind === "start" || ((job.kind === "install" || job.kind === "change") && UNDOABLE.has(job.step)))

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

export function byState(apps: readonly ServerApp[]) {
  const named = apps.toSorted((a, b) => a.title.localeCompare(b.title))
  return {
    waiting: named.filter((a) => a.state === "draft"),
    here: named.filter((a) => a.state !== "draft" && a.state !== "removed"),
    removed: named.filter((a) => a.state === "removed"),
  }
}
