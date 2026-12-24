import { clip, isRecord, texts, whole } from "./card-props"

export const REPAIR_READ = "repair_card"

const STATUSES = ["asked", "running", "fixed", "unfixed", "declined", "flaky"] as const
export type RepairStatus = (typeof STATUSES)[number]
const VERDICTS = ["fixed", "unfixed", "upstream", "needs-owner"] as const
export type RepairVerdictKind = (typeof VERDICTS)[number]

const MAX_REF = 200
const MAX_CAUSE = 600
const MAX_TEXT = 1200
const MAX_CHECK = 20

export interface RepairVerdictView {
  verdict: RepairVerdictKind
  cause: string
  evidence: string
  tried: string
  next: string
}

export interface RepairView {
  id: string
  skill: string
  ref: string
  run: string
  status: RepairStatus
  verdict?: RepairVerdictView
  regressedAt: number
  /** What to look at in the fix: checks it loosened and rights it added */
  check: readonly string[]
  link: string
  readAt: number
}

function readVerdict(v: unknown): RepairVerdictView | undefined {
  if (!isRecord(v)) return undefined
  const verdict = VERDICTS.find((x) => x === v.verdict)
  const cause = clip(v.cause, MAX_CAUSE)
  if (!verdict || !cause) return undefined
  return {
    verdict,
    cause,
    evidence: clip(v.evidence, MAX_TEXT),
    tried: clip(v.tried, MAX_TEXT),
    next: clip(v.next, MAX_TEXT),
  }
}

/** A repair as the server keeps it, from repair_verdict's or repair_card's card; undefined when it is neither. */
export function readRepair(raw: unknown): RepairView | undefined {
  const r = isRecord(raw) && isRecord(raw.card) ? raw.card : undefined
  const status = STATUSES.find((s) => s === r?.status)
  const id = clip(r?.id, 64)
  const ref = clip(r?.ref, MAX_REF)
  if (!r || !status || !id || !ref) return undefined
  return {
    id,
    skill: clip(r.skill, 64),
    ref,
    run: clip(r.run, 64),
    status,
    verdict: readVerdict(r.verdict),
    regressedAt: whole(r.regressedAt),
    check: texts(r.check, MAX_CHECK, MAX_CAUSE),
    link: typeof r.link === "string" ? r.link : "",
    readAt: whole(r.readAt),
  }
}

export function isSettled(status: RepairStatus): boolean {
  return status !== "asked" && status !== "running"
}

const READ_MS = 15_000
const READ_FOR_MS = 2 * 60 * 60_000

/** When to read a repair again, or undefined to stop: only while it goes on, for at most two hours. */
export function nextRead(status: RepairStatus, spentMs: number): number | undefined {
  return isSettled(status) || spentMs >= READ_FOR_MS ? undefined : READ_MS
}

export type RepairTone = "ok" | "warn" | "danger" | "neutral"

export function repairTone(v: RepairView): RepairTone {
  if (v.regressedAt > 0) return "danger"
  switch (v.status) {
    case "fixed":
      return "ok"
    case "unfixed":
      return "warn"
    default:
      return "neutral"
  }
}

export interface RepairWatch {
  read: () => Promise<RepairView | undefined>
  after: (ms: number, f: () => void) => () => void
  hidden: () => boolean
  now: () => number
  onView: (v: RepairView) => void
}

const TRIES = 3
const HIDDEN_MS = 1000

/** Reads a repair again while it goes on; waits while the page is hidden and gives up after three failed reads. */
export function watchRepair(id: string, w: RepairWatch): () => void {
  const started = w.now()
  let failed = 0
  let cancel: (() => void) | undefined
  let closed = false
  const later = (ms: number) => {
    cancel = w.after(ms, check)
  }
  const check = () => {
    cancel = undefined
    if (w.hidden()) {
      later(HIDDEN_MS)
      return
    }
    w.read().then(
      (v) => {
        if (closed) return
        if (v?.id === id) {
          failed = 0
          w.onView(v)
        } else failed += 1
        const ms = v ? nextRead(v.status, w.now() - started) : READ_MS
        if (ms !== undefined && failed < TRIES) later(ms)
      },
      () => {
        failed += 1
        if (!closed && failed < TRIES) later(READ_MS)
      },
    )
  }
  check()
  return () => {
    closed = true
    cancel?.()
  }
}
