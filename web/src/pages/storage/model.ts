import type { Status } from "@popcan/ui"
import type {
  BucketCard,
  BucketMove,
  StorageCan,
  StorageCard,
  StorageFollow,
  StorageProvider,
  StoragesPage,
  StorageTried,
  StorageTry,
} from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { has, locale, t, type MessageKey } from "../../i18n"
import { bytes, shortDate } from "../../lib/format"
import { saidWhen } from "../settings/said"

export const LARGE_FOLDER = 10_000

const and = new Intl.ListFormat(locale, { type: "conjunction" })
export const listed = (names: readonly string[]): string => and.format(names)

const camel = (code: string) => code.replaceAll(/-([a-z])/g, (_, c: string) => c.toUpperCase())

/** What the server refuses, in plain words, when it says it with a code. */
export function refusal(e: unknown): string | undefined {
  const key = `storage.error.${camel(codeOf(e) ?? "")}`
  return has(key) ? t(key) : undefined
}

export const filesText = (count: number) => t("storage.count.files", { count })
export const appOf = (b: Pick<BucketCard, "app" | "title">) => b.title || b.app || t("storage.some.app")

/** A length of time as people say it. */
export function about(seconds: number): string {
  const minutes = Math.round(seconds / 60)
  if (minutes < 1) return t("storage.about.moment")
  if (minutes < 90) return t("storage.about.minutes", { count: minutes })
  const hours = Math.round(minutes / 60)
  if (hours < 48) return t("storage.about.hours", { count: hours })
  return t("storage.about.days", { count: Math.round(hours / 24) })
}

type Warned = NonNullable<StorageCard["warning"]>
export const WARNINGS = {
  "no-backup": "storage.warning.noBackup",
  "same-disk": "storage.warning.sameDisk",
  "same-account": "storage.warning.sameAccount",
} as const satisfies Record<Warned, MessageKey>

const TITLES = {
  "no-backup": "storage.warning.noBackupTitle",
  "same-disk": "storage.warning.sameDiskTitle",
  "same-account": "storage.warning.sameAccountTitle",
} as const satisfies Record<Warned, MessageKey>

/** The one warning about files, as a title and what it means. */
export function warningText(w: Warned, name: string, kind: StorageCard["kind"]): { title: string; text: string } {
  const text =
    w === "no-backup"
      ? t(kind === "own" ? "storage.warning.noBackupText" : "storage.warning.noBackupOutside", { name })
      : w === "same-disk"
        ? t("storage.warning.sameDiskText")
        : t("storage.warning.sameAccountText", { name })
  return { title: t(TITLES[w]), text }
}

export const isAway = (s: Pick<StorageCard, "state">) =>
  s.state === "away" || s.state === "refused" || s.state === "disk-away"

/** The storage that takes over from this one on another disk. */
export const nextOf = (s: Pick<StorageCard, "id">, all: readonly StorageCard[]) =>
  all.find((x) => x.follows?.storage === s.id)

export const isShifting = (s: Pick<StorageCard, "follows">) => s.follows !== undefined && s.follows.until === undefined
export const makingFailed = (s: Pick<StorageCard, "making">) =>
  s.making?.status === "failed" || s.making?.status === "stopped"

/** Where a storage is. disks: the server has more than one. */
export function whereText(s: StorageCard, providers: readonly StorageProvider[], disks = false): string {
  if (s.kind === "outside") {
    const name = providers.find((p) => p.id === s.provider)?.name
    return name && name !== s.name ? t("storage.card.at", { name }) : t("storage.card.provider")
  }
  const disk = s.disk && s.diskName
  if (s.server)
    return disk ? t("storage.card.disk", { name: s.server, disk }) : t("storage.card.server", { name: s.server })
  if (disk) return t("storage.card.diskHere", { disk })
  return t(disks && !s.disk ? "storage.card.mainDisk" : "storage.card.here")
}

const countOf = ({ done, all }: StorageFollow) => ({ done, all })

/** The state of a storage in one line: what is wrong, else its warning, else that it works. */
export function stateOf(s: StorageCard, now: number, next?: StorageCard): { status: Status; text: string } {
  const when = saidWhen(s.since, now)
  switch (s.state) {
    case "making":
      return makingFailed(s)
        ? { status: "error", text: t("storage.card.failed") }
        : { status: "busy", text: t("storage.card.making") }
    case "away":
      return { status: "error", text: t("storage.card.away", { when }) }
    case "refused":
      return { status: "error", text: t("storage.card.refused", { when }) }
    case "disk-away":
      return { status: "error", text: t("storage.card.diskAway") }
    case "no-writes":
      return { status: "error", text: t("storage.card.noWrites") }
    case "nearly-full":
      return { status: "warn", text: t("storage.card.full") }
    default:
      if (isShifting(s) && s.follows) return { status: "busy", text: t("storage.card.coming", countOf(s.follows)) }
      if (next?.follows)
        return next.follows.until === undefined
          ? { status: "busy", text: t("storage.card.leaving", countOf(next.follows)) }
          : { status: "off", text: t("storage.card.left", { date: shortDate(next.follows.until) }) }
      return s.warning
        ? { status: "warn", text: t(WARNINGS[s.warning]) }
        : { status: "ok", text: t("storage.card.works") }
  }
}

export function figuresOf(s: StorageCard, now: number): { figure: string; under: string } {
  if (s.kind === "own" && s.state !== "disk-away")
    return {
      figure: t("storage.card.free", { size: bytes(s.free) }),
      under:
        s.used > 0 ? t("storage.card.usedOf", { used: bytes(s.used), total: bytes(s.total) }) : t("storage.card.empty"),
    }
  return {
    figure: t("storage.card.used", { size: bytes(s.used) }),
    under:
      isAway(s) && s.measured > 0 ? t("storage.card.asOf", { when: saidWhen(s.measured, now) }) : t("storage.card.pay"),
  }
}

/** How far a move is, in whole percent. */
export function percentOf(m: Pick<BucketMove, "bytes" | "doneBytes" | "files" | "doneFiles" | "step">): number {
  const [done, all] = m.step === "compare" || m.bytes === 0 ? [m.doneFiles, m.files] : [m.doneBytes, m.bytes]
  if (all <= 0) return m.step === "switch" || m.step === "wait" ? 100 : 0
  return Math.max(0, Math.min(100, Math.floor((done / all) * 100)))
}

type Running = BucketMove & { step: "copy" | "compare" | "wait" | "switch" }
const RUNS: ReadonlySet<BucketMove["step"]> = new Set(["copy", "compare", "wait", "switch"])
export const runs = (m: BucketMove | undefined): m is Running => m !== undefined && RUNS.has(m.step)
/** Nothing else can be done with the files of a bucket until this is over. */
export const holds = (m: BucketMove | undefined) => runs(m) || m?.step === "open"

export interface Said {
  status: Status
  title: string
  text: string
}

function troubleOf(s: StorageCard): Said | undefined {
  const { name } = s
  const apps = s.affected.map((a) => a.title || a.app)
  switch (s.state) {
    case "away":
    case "refused":
      return {
        status: "warn",
        title: t(s.state === "away" ? "storage.head.away" : "storage.head.refused", { name }),
        text:
          apps.length > 0
            ? t("storage.head.awayText", { apps: listed(apps), count: apps.length })
            : t("storage.head.awayNone"),
      }
    case "disk-away":
      return {
        status: "error",
        title: t("storage.head.diskAway", { name }),
        text:
          apps.length > 0
            ? t("storage.head.diskAwayText", { apps: listed(apps), count: apps.length })
            : t("storage.head.diskAwayNone"),
      }
    case "no-writes":
      return {
        status: "error",
        title: t("storage.head.noWrites", { name }),
        text: t("storage.head.noWritesText", { free: bytes(s.free) }),
      }
    case "nearly-full":
      return {
        status: "warn",
        title: t("storage.head.full", { name }),
        text: t("storage.head.fullText", { free: bytes(s.free) }),
      }
    case "making":
      return makingFailed(s)
        ? { status: "error", title: t("storage.head.failed", { name }), text: t("storage.head.failedText") }
        : undefined
    default:
      return undefined
  }
}

function bucketTrouble(b: BucketCard): Said | undefined {
  const { name } = b
  if (b.state === "gone")
    return { status: "error", title: t("storage.head.gone", { bucket: name }), text: t("storage.head.goneText") }
  if (b.state === "waits")
    return { status: "warn", title: t("storage.head.waits", { bucket: name }), text: t("storage.head.waitsText") }
  return undefined
}

/** Whether all is well, in one sentence, and who feels it when it is not. */
export function headOf(
  { storages, old }: Pick<StoragesPage, "storages" | "old">,
  buckets: readonly BucketCard[],
): Said {
  const lost = buckets.map(bucketTrouble).find((x) => x !== undefined)
  if (lost) return lost
  const bad = storages.flatMap((s) => {
    const said = troubleOf(s)
    return said ? [{ s, said }] : []
  })
  const [first] = bad
  if (first && bad.length === 1) return first.said
  if (first)
    return {
      status: bad.some((b) => b.said.status === "error") ? "error" : "warn",
      title: t("storage.head.many", { count: bad.length }),
      text: t("storage.head.manyText", { names: listed(bad.map((b) => b.s.name)) }),
    }
  const making = storages.find((s) => s.state === "making")
  if (making)
    return {
      status: "busy",
      title: t("storage.head.making", { name: making.name }),
      text: t("storage.head.makingText"),
    }
  const [only] = storages
  if (only && storages.length === 1 && buckets.length === 0 && old.length === 0)
    return { status: "ok", title: t("storage.head.ready", { name: only.name }), text: t("storage.head.readyText") }
  const moving = buckets.filter((b) => runs(b.move))
  const [one] = moving
  const shifting = storages.find(isShifting)
  const left = old.filter((o) => o.until === 0 && !o.kept)
  const apps = new Set(buckets.filter((b) => b.app && !b.gone).map((b) => b.app))
  return {
    status: "ok",
    title: t("storage.head.fine", { count: storages.length }),
    text: shifting?.follows
      ? t("storage.head.toDisk", { name: shifting.name, ...countOf(shifting.follows) })
      : one?.move && moving.length === 1
        ? t("storage.head.moving", { bucket: one.name, name: one.move.to.name, app: appOf(one) })
        : one
          ? t("storage.head.movingMany", { count: moving.length })
          : left.length > 0
            ? t("storage.head.old", { size: bytes(left.reduce((n, o) => n + o.bytes, 0)) })
            : t("storage.head.fineText", { count: apps.size }),
  }
}

export function bucketText(b: BucketCard): string {
  const app = appOf(b)
  if (b.measured === 0) return t(b.gone ? "storage.row.unmeasuredGone" : "storage.row.unmeasured", { app })
  return t(b.gone ? "storage.row.gone" : "storage.row.used", { app, size: bytes(b.bytes), files: filesText(b.files) })
}

/** What stands at the end of the row of a bucket: what is wrong or goes on, else nothing. */
export function bucketState(b: BucketCard): { status: Status; text: string } | undefined {
  switch (b.state) {
    case "gone":
      return { status: "error", text: t("storage.row.lost") }
    case "waits":
      return { status: "warn", text: t("storage.row.waits") }
    case "making":
      return { status: "busy", text: t("storage.row.making") }
    default:
  }
  const m = b.move
  if (runs(m)) {
    if (m.paused) return { status: "off", text: t("storage.row.paused") }
    if (m.code) return { status: "error", text: t("storage.row.still") }
    if (m.step !== "copy") return { status: "busy", text: t("storage.row.movingPlain") }
    return { status: "busy", text: t("storage.row.moving", { percent: percentOf(m) }) }
  }
  if (b.state === "away") return { status: "error", text: t("storage.row.away") }
  if (b.state === "no-writes") return { status: "error", text: t("storage.row.noWrites") }
  return undefined
}

type What = Exclude<StorageTried["what"], "if-none-match" | "if-match" | "copy-parts"> | "conditions" | "copyParts"
export interface Tried {
  what: What
  answer: StorageTried["answer"]
}

const WHAT = {
  "if-none-match": "conditions",
  "if-match": "conditions",
  "copy-parts": "copyParts",
} as const
const RANK = ["yes", "open", "no", "failed"] as const

/** The results as people understand them: both conditions are one, and the worse answer counts. */
export function resultsOf(results: readonly StorageTried[]): Tried[] {
  const all = new Map<What, StorageTried["answer"]>()
  for (const { what, answer } of results) {
    const id = what === "if-none-match" || what === "if-match" || what === "copy-parts" ? WHAT[what] : what
    const before = all.get(id)
    if (before === undefined || RANK.indexOf(answer) > RANK.indexOf(before)) all.set(id, answer)
  }
  return [...all].map(([what, answer]) => ({ what, answer }))
}

/** What a storage can do, as its last test left it. */
export function canOf(c: StorageCan): Tried[] {
  const all: [What, "yes" | "no" | "unknown"][] = [
    ["make", c.makeBuckets],
    ["parts", c.parts],
    ["conditions", c.ifMatch === "no" || c.ifNoneMatch === "no" ? "no" : c.ifMatch],
    ["half", c.refusesHalf],
    ["tags", c.tags],
  ]
  return all.flatMap(([what, answer]) => (answer === "unknown" ? [] : [{ what, answer }]))
}

export const limitsOf = (results: readonly Tried[]): number => results.filter((r) => r.answer === "no").length

type Code = NonNullable<StorageTry["code"]>
/** Failures the form itself says, beside the field they are about. */
export const FIELD_OF: Partial<Record<Code, "key" | "address" | "bucket">> = {
  "unknown-key": "key",
  "may-not-list": "bucket",
  address: "address",
}
/** Failures another bucket solves. */
export const OF_BUCKET: ReadonlySet<Code | undefined> = new Set<Code>(["may-not-list", "not-empty", "backups"])

export function badText(test: StorageTry, name: string): { title: string; text: string } {
  const say = (title: MessageKey, text: MessageKey) => ({ title: t(title, { name }), text: t(text, { name }) })
  switch (test.code) {
    case "unreachable":
      return say("storage.test.bad.unreachable", "storage.test.bad.unreachableText")
    case "address":
      return say("storage.test.bad.address", "storage.test.bad.addressText")
    case "unknown-key":
      return { title: t("storage.test.bad.other"), text: t("storage.test.bad.key", { name }) }
    case "may-not-list":
      return say("storage.test.bad.mayNotList", "storage.test.bad.mayNotListText")
    case "may-not-write":
      return say("storage.test.bad.mayNotWrite", "storage.test.bad.mayNotWriteText")
    case "may-not-delete":
      return say("storage.test.bad.mayNotDelete", "storage.test.bad.mayNotDeleteText")
    case "disk-away":
      return say("storage.test.bad.diskAway", "storage.test.bad.diskAwayText")
    case "late":
      return say("storage.test.bad.late", "storage.test.bad.lateText")
    case "clock":
      return {
        title: t("storage.test.bad.clock"),
        text: test.minutes
          ? t(test.minutes < 0 ? "storage.test.bad.clockBehind" : "storage.test.bad.clockAhead", {
              count: Math.abs(test.minutes),
            })
          : t("storage.test.bad.clockText"),
      }
    case "not-empty":
      return say("storage.test.bad.notEmpty", "storage.test.bad.notEmptyText")
    case "backups":
      return say("storage.test.bad.backups", "storage.test.bad.backupsText")
    default:
      return say("storage.test.bad.other", "storage.test.bad.otherText")
  }
}

/** Why a move stands still. */
export function stillText(m: BucketMove, app: string, now: number): string {
  const code = m.code ?? "other"
  const name = (m.side === "from" ? m.from : m.to).name
  if (m.file) return t("storage.still.file", { name, file: m.file })
  const key = code === "not-trusted" ? "notTrusted" : code
  return t(`storage.still.${key}`, { name, app, when: saidWhen(m.since, now) })
}
