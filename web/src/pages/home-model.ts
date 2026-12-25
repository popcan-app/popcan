import {
  parseWidget,
  widgetAccentColors,
  widgetBlockAt,
  widgetFaceEntryAt,
  type ActionField,
  type WidgetBlock,
  type WidgetColor,
  type WidgetDefinition as KitWidget,
  type WidgetFieldDef,
} from "@popcan/ui"
import type {
  BackupStatus,
  Device,
  HomeWidget,
  InboxItem,
  ServerStats,
  SetupProgress,
  Status,
  TapAnswer,
} from "../api/api.gen"
import { type MessageKey, t } from "../i18n"
import { linkPath, panelPath } from "../lib/links"
import type { TapOutcome } from "../lib/widget-taps"
import { optionLabel } from "./automation-model"
import { MAX_PROMPT } from "./addresses"
import { keyToSave } from "./backups-model"

const GB = 1024 ** 3

export const WIDGET_ICONS = [
  "bell",
  "bot",
  "calendar",
  "camera",
  "cart",
  "chart",
  "clock",
  "code",
  "globe",
  "hard-drive",
  "heart",
  "key-round",
  "layout-grid",
  "list-checks",
  "mail",
  "newspaper",
  "package",
  "play",
  "smartphone",
  "sparkles",
  "star",
  "trophy",
  "wallet",
  "zap",
] as const

export type WidgetIcon = (typeof WIDGET_ICONS)[number]

const slugRe = /^[a-z](?:[a-z0-9-]{0,62}[a-z0-9])?$/
const fnRe = /^[A-Za-z_][A-Za-z0-9_]{0,63}$/

export interface Ref {
  slug: string
  fn: string
}

export function refOf(ref: string | undefined): Ref | undefined {
  if (!ref) return undefined
  const at = ref.indexOf("#")
  if (at < 0) return undefined
  const slug = ref.slice(0, at)
  const fn = ref.slice(at + 1)
  if (!slugRe.test(slug) || slug === "types" || !fnRe.test(fn) || fn === "meta") return undefined
  return { slug, fn }
}

/** The prompt of an address, which anyone may have written: without marks that hide a part of it. An empty one only asks for the cursor. */
export function promptOf(query: URLSearchParams): string | undefined {
  const p = query
    .get("prompt")
    ?.replaceAll(/[\p{Cc}\u200b\u202a-\u202e\u2060-\u206f\ufeff\u{e0000}-\u{e0fff}]/gu, (c) =>
      c === "\n" || c === "\t" ? c : "",
    )
    .replaceAll(/\s*\n\s*\n\s*/g, "\n\n")
    .trim()
  return p?.slice(0, MAX_PROMPT)
}

export function greeting(now: number, name: string | undefined): string {
  const hour = new Date(now).getHours()
  const at = hour >= 5 && hour < 12 ? "morning" : hour >= 12 && hour < 18 ? "afternoon" : "evening"
  return t(`home.greeting.${at}`, { name: name?.trim() || "none" })
}

export function skillPath(slug: string | undefined): string | undefined {
  return slug && slugRe.test(slug) && slug !== "types" ? `/skills/${encodeURIComponent(slug)}` : undefined
}

export function skillOf(rest: string | undefined): string | undefined {
  const slug = rest?.split("/")[0]
  return slug && slugRe.test(slug) ? slug : undefined
}

const runRe = /^run_[a-z2-7]{16}$/

export function widgetOf(w: HomeWidget): KitWidget | undefined {
  if (w.builtin || !w.definition) return undefined
  const parsed = parseWidget(w.definition)
  return parsed.ok ? parsed.value : undefined
}

export function actionFields(
  defs: readonly (Omit<WidgetFieldDef, "kind"> & { kind: string })[] | undefined,
): ActionField[] {
  const out: ActionField[] = []
  for (const f of defs ?? []) {
    const base = { name: f.name, label: f.label, description: f.description, required: f.required }
    switch (f.kind) {
      case "text":
        out.push({ ...base, kind: "text", placeholder: f.placeholder, maxLength: f.maxLength, multiline: f.multiline })
        break
      case "number":
        out.push({ ...base, kind: "number", min: f.min, max: f.max, step: f.step, unit: f.unit })
        break
      case "select":
        if (f.options && f.options.length > 0) out.push({ ...base, kind: "select", options: f.options })
        break
      case "switch":
        out.push({ ...base, kind: "switch" })
        break
    }
  }
  return out
}

/** What a press on a widget is called, the fields to ask for first and the skill that gets them. */
export interface WidgetTarget {
  label: string
  fields: ActionField[]
  skill?: string
}

function labelIn(block: WidgetBlock, action: string): { label: string; fields?: WidgetFieldDef[] } | undefined {
  switch (block.type) {
    case "button":
    case "cta":
      return block.action === action ? { label: block.label, fields: block.fields } : undefined
    case "shortcuts":
    case "gallery": {
      const item = block.items.find((i) => i.action === action)
      return item ? { label: item.label } : undefined
    }
    case "prompt":
    case "check":
    case "counter":
    case "choice":
      return (block.action ?? "") === action ? { label: block.label ?? "" } : undefined
    case "scroll": {
      const item = block.items.find((i) => i.action === action)
      return item ? { label: item.title } : undefined
    }
    default:
      return undefined
  }
}

type FaceEntry = NonNullable<ReturnType<typeof widgetFaceEntryAt>>

const entryLabel = (entry: FaceEntry) =>
  "label" in entry ? { label: entry.label, fields: entry.fields } : { label: entry.title }

function faceAction(widget: KitWidget, action: string, path: string) {
  const entry = widgetFaceEntryAt(widget, path)
  return entry?.action === action ? entryLabel(entry) : undefined
}

/** What an action may be; a web address never is. */
function known(action: string): boolean {
  if (action === "" || action === "answer" || runRe.test(action) || refOf(action)) return true
  return linkPath(action) !== undefined
}

export function actionTarget(widget: KitWidget, action: string, path: string): WidgetTarget | undefined {
  const block = widgetBlockAt(widget, path)
  const found = block ? labelIn(block, action) : faceAction(widget, action, path)
  if (!found) return undefined
  if (!known(action)) return undefined
  return { label: found.label || widget.title, fields: actionFields(found.fields), skill: refOf(action)?.slug }
}

export interface TapNotice {
  ok: boolean
  text: string
  /** The Inbox item that waits for the owner. */
  inbox?: string
}

export function openedPage(answer: { outcome: string; open?: string }): string | undefined {
  return answer.outcome === "open" && answer.open && panelPath(answer.open) ? answer.open : undefined
}

export function openedRun(answer: TapAnswer): string | undefined {
  return answer.outcome === "open" && answer.run && runRe.test(answer.run) ? answer.run : undefined
}

const refusedText = {
  busy: "home.tap.refused.busy",
  changed: "home.tap.refused.changed",
  denied: "home.tap.refused.denied",
  failed: "home.tap.refused.failed",
  gone: "home.tap.refused.gone",
  input: "home.tap.refused.input",
  limit: "home.tap.refused.limit",
  lost: "home.tap.refused.lost",
  not_approved: "home.tap.refused.notApproved",
  nothing_to_undo: "home.tap.refused.nothingToUndo",
  paused: "home.tap.refused.paused",
} as const satisfies Record<NonNullable<TapAnswer["reason"]>, MessageKey>

/** What the owner is told about a press; nothing when the card itself shows it. */
export function tapNotice(out: TapOutcome, name: string, shows: boolean): TapNotice | undefined {
  if (out.kind === "lost") return { ok: false, text: t("home.tap.lost", { name }) }
  if (out.kind === "failed") return { ok: false, text: t("home.run.failed", { name }) }
  const { outcome, reason, inbox } = out.answer
  switch (outcome) {
    case "started":
      return shows ? undefined : { ok: true, text: t("home.run.started", { name }) }
    case "confirm":
      return { ok: true, text: t("home.tap.confirm", { name }), inbox }
    case "stale":
      return { ok: false, text: t("home.tap.stale", { name }) }
    case "refused":
      return { ok: false, text: t(refusedText[reason ?? "failed"], { name }) }
    default:
      return undefined
  }
}

function faceEntries({ face }: KitWidget): FaceEntry[] {
  const parts = [face, face?.s, face?.m, face?.l]
  return parts.flatMap((part): FaceEntry[] => part?.buttons ?? []).concat(parts.flatMap((part) => part?.rows ?? []))
}

function walk(blocks: readonly WidgetBlock[], fn: (b: WidgetBlock) => void) {
  for (const b of blocks) {
    fn(b)
    if (b.type === "row") walk(b.blocks, fn)
  }
}

export function failingLabels(widget: KitWidget, failing: readonly string[] | undefined): string[] {
  const out: string[] = []
  if (!failing?.length) return out
  const add = (label: string) => {
    const name = label || widget.title
    if (!out.includes(name)) out.push(name)
  }
  for (const entry of faceEntries(widget))
    if (entry.action && failing.includes(entry.action)) add(entryLabel(entry).label)
  walk(widget.blocks, (b) => {
    for (const action of failing) {
      const found = labelIn(b, action)
      if (found) add(found.label)
    }
  })
  return out
}

export interface WidgetActions {
  ask: boolean
  openSkill?: string
}

export function actionsOf(w: HomeWidget): WidgetActions {
  return { ask: !w.builtin, openSkill: w.builtin ? undefined : skillPath(w.skill) }
}

export type NeedsTone = "neutral" | "primary" | "agent" | "ok" | "warn" | "danger"
export type NeedsIcon = "shield" | "key" | "chat" | "bell"

export function needsLook(item: Pick<InboxItem, "kind">): { tone: NeedsTone; icon: NeedsIcon } {
  switch (item.kind) {
    case "approval":
      return { tone: "agent", icon: "shield" }
    case "question":
      return { tone: "primary", icon: "key" }
    case "message":
      return { tone: "ok", icon: "chat" }
    default:
      return { tone: "neutral", icon: "bell" }
  }
}

export interface ServerView {
  cpu: number[]
  cpuNow: number
  memory: { used: number; total: number }
  disk: { used: number; total: number }
  diskPercent: number
  uptimeDays?: number
  uptimeHours?: number
  temperature?: number
}

function gb(n: number): number {
  return Number.isFinite(n) && n > 0 ? Math.round((n / GB) * 10) / 10 : 0
}

export function serverView(s: ServerStats): ServerView | undefined {
  if (!s.available) return undefined
  const ratio = s.diskTotal > 0 ? s.diskUsed / s.diskTotal : 0
  const days = Math.floor(s.uptimeSec / 86_400)
  return {
    cpu: s.cpu.filter(Number.isFinite),
    cpuNow: Number.isFinite(s.cpuNow) ? s.cpuNow : 0,
    memory: { used: gb(s.memoryUsed), total: gb(s.memoryTotal) },
    disk: { used: gb(s.diskUsed), total: gb(s.diskTotal) },
    diskPercent: Math.round(ratio * 100),
    uptimeDays: s.uptimeSec > 0 && days >= 1 ? days : undefined,
    uptimeHours: s.uptimeSec > 0 && days < 1 ? Math.floor(s.uptimeSec / 3600) : undefined,
    temperature: s.tempC && s.tempC > 0 ? Math.round(s.tempC) : undefined,
  }
}

export type HomeNeed =
  | { id: "phone"; kind: "phone"; gaveUp: boolean; restart: boolean }
  | { id: string; kind: "ask"; item: InboxItem }
  | { id: "space"; kind: "space"; percent: number; free: number }
  | { id: "key"; kind: "key"; key: string; broken: boolean }
  | {
      id: "setup" | "phone"
      kind: "setup"
      open: SetupProgress["steps"][number]["step"][]
      of: number
      /** The phone cannot come up before the owner does something about it */
      stuck?: "host" | "space" | "download"
    }

const needRank = { phone: 0, setup: 1, ask: 2, space: 3, key: 4 } as const

const byNeed = (a: HomeNeed, b: HomeNeed) =>
  needRank[a.kind] - needRank[b.kind] ||
  (a.kind === "ask" && b.kind === "ask" ? b.item.createdAt - a.item.createdAt || (a.id < b.id ? 1 : -1) : 0)

export interface NeedSources {
  inbox?: readonly InboxItem[]
  device?: Pick<Device, "work" | "offSince" | "gaveUp" | "state">
  /** The disk of the server, and whether the owner's limit calls it low */
  space?: Pick<Status, "lowSpace" | "diskBytes" | "freeBytes">
  backups?: Pick<BackupStatus, "keys" | "keyBroken">
  /** The key the owner says is saved; nothing while that is not known yet. */
  savedKey?: string
  setup?: Pick<SetupProgress, "steps" | "phone">
}

function stuckPhone(phone: SetupProgress["phone"]) {
  const { code, off, ready, download } = phone
  if (off || ready || download?.state === "downloading") return undefined
  return code === "host" || code === "space" || code === "download" ? code : undefined
}

/** Everything that waits for the owner, each thing once. A sign-in and its copy in the Inbox are one. */
export function needsOf({ inbox, device, space, backups, savedKey, setup }: NeedSources): HomeNeed[] {
  const out: HomeNeed[] = []
  const open = setup?.steps.filter((s) => !s.done).map((s) => s.step) ?? []
  const of = setup?.steps.length ?? 0
  const stuck = setup && stuckPhone(setup.phone)
  if (stuck) out.push({ id: "phone", kind: "setup", open, of, stuck })
  if (open.length > 0) out.push({ id: "setup", kind: "setup", open, of })
  const neverOn = setup?.phone.off === true && open.includes("services") && !device?.gaveUp
  if (!stuck && !neverOn && device && !device.work && (device.offSince || device.gaveUp))
    out.push({ id: "phone", kind: "phone", gaveUp: device.gaveUp === true, restart: device.state === "failed" })
  const seen = new Set<string>()
  for (const item of inbox ?? []) {
    const same = item.signIn || item.id
    if (!item.needsYou || seen.has(same)) continue
    seen.add(same)
    out.push({ id: item.id, kind: "ask", item })
  }
  if (space?.lowSpace) {
    const percent = Math.round((1 - space.freeBytes / space.diskBytes) * 100)
    out.push({ id: "space", kind: "space", percent, free: gb(space.freeBytes) })
  }
  const key = keyToSave(backups, savedKey)
  if (backups?.keyBroken) out.push({ id: "key", kind: "key", key: "", broken: true })
  else if (key) out.push({ id: "key", kind: "key", key, broken: false })
  return out.toSorted(byNeed)
}

/** What the owner answered on this page. It stays in its place until the page is left or the same thing comes back. */
export interface Answered {
  need: HomeNeed
  done: string
  /** The server no longer counts it */
  gone: boolean
}

export type Answers = readonly Answered[]

export function answersAfter(answers: Answers, needs: readonly HomeNeed[]): Answers {
  const now = new Set(needs.map((n) => n.id))
  const next = answers.flatMap((a): Answered[] => {
    if (now.has(a.need.id)) return a.gone ? [] : [a]
    return [a.gone ? a : { ...a, gone: true }]
  })
  return next.length === answers.length && next.every((a, i) => a === answers[i]) ? answers : next
}

export interface NeedRows {
  rows: { need: HomeNeed; done?: string }[]
  /** How many still wait, those that are not shown too */
  waiting: number
  more: number
}

const MAX_ASKS = 5

/** The rows of Home: the newest requests of the Inbox, and every one the owner opened or answered here. */
export function needRows(
  needs: readonly HomeNeed[],
  answers: Answers,
  /** Requests the Inbox has beyond the page that was read */
  beyond: number,
  opened: ReadonlySet<string>,
): NeedRows {
  const done = new Map(answers.map((a) => [a.need.id, a.done]))
  const open = needs.filter((n) => !done.has(n.id))
  const asks = open.filter((n) => n.kind === "ask")
  const shown = new Set(asks.filter((n, i) => i < MAX_ASKS || opened.has(n.id)).map((n) => n.id))
  const rows = [
    ...open.filter((n) => n.kind !== "ask" || shown.has(n.id)).map((need) => ({ need })),
    ...answers.map(({ need, done: text }) => ({ need, done: text })),
  ].toSorted((a, b) => byNeed(a.need, b.need))
  const unread = asks.length + Math.max(0, beyond)
  return { rows, waiting: open.length - asks.length + unread, more: unread - shown.size }
}

/** Whether the row says all there is to an approval, so that it can be allowed without opening it. */
export function plainApproval(i: InboxItem): boolean {
  return (
    i.kind === "approval" &&
    !i.body.trim() &&
    !i.details &&
    !i.payment &&
    !i.limit &&
    !i.fields?.length &&
    !i.fromVisitors
  )
}

/** How a request ended, or nothing while it still waits. */
export function outcomeOf(i: InboxItem): string | undefined {
  switch (i.status) {
    case "allowed":
      return t(i.answer === "allow-always" ? "inbox.approval.allowedAlways" : "inbox.approval.allowedOnce")
    case "denied":
      return t("inbox.approval.denied")
    case "expired":
      return t("inbox.approval.expired")
    case "answered":
      return i.kind === "question" && i.answer && !i.fields?.length
        ? t("home.needs.chosen", { answer: optionLabel(i.answer) })
        : t("home.needs.answered")
    default:
      return undefined
  }
}

const FLAT: Record<HomeWidget["accent"], WidgetColor> = { ...widgetAccentColors, neutral: "slate" }

/** The one colour of a card on Home. */
export function flatColor(accent: HomeWidget["accent"]): WidgetColor {
  return FLAT[accent]
}
