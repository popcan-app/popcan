import { clip, isRecord, picture, records, whole, type CardToolResult } from "./card-props"

export const RUN_READ = "runs_card"
export const RUN_STOP = "runs_stop"

const STATUSES = ["queued", "running", "waiting", "continued", "done", "failed", "cancelled", "queued-timeout"] as const
export type RunStatus = (typeof STATUSES)[number]

const MAX_STEPS = 30
const MAX_REQUESTS = 10
const MAX_TEXT = 300
const MAX_LONG = 8 << 10

export interface RunView {
  run: string
  ref: string
  status: RunStatus
  steps: readonly { at: number; label: string }[]
  earlier: number
  result: string
  cut: boolean
  error: string
  ranSeconds: number
  finishedAt: number
  requests: readonly { id: string; title: string; link: string }[]
  canStop: boolean
  /** Unix seconds. */
  readAt: number
}

export interface RunState {
  view: RunView
  picture?: string
}

export function readRun(raw: unknown): RunView | undefined {
  const r = isRecord(raw) && isRecord(raw.card) ? raw.card : undefined
  const status = STATUSES.find((s) => s === r?.status)
  if (!r || !status || typeof r.run !== "string" || !r.run || r.run.length > 64) return undefined
  return {
    run: r.run,
    status,
    ref: clip(r.ref, MAX_TEXT) || r.run,
    steps: records(r.steps, MAX_STEPS).map((s) => ({ at: whole(s.at), label: clip(s.label, MAX_TEXT) })),
    earlier: whole(r.earlier),
    result: clip(r.result, MAX_LONG),
    cut: r.cut === true,
    error: clip(r.error, MAX_LONG),
    ranSeconds: whole(r.ranSeconds),
    finishedAt: whole(r.finishedAt),
    requests: records(r.requests, MAX_REQUESTS).map((q, i) => ({
      id: clip(q.id, 64) || String(i),
      title: clip(q.title, MAX_TEXT),
      link: typeof q.link === "string" ? q.link : "",
    })),
    canStop: r.canStop === true,
    readAt: whole(r.readAt),
  }
}

export function readResult(r: CardToolResult): RunState | undefined {
  const view = readRun(r.data)
  return view && { view, picture: picture(r.images?.screen) }
}

export function isOver(status: RunStatus): boolean {
  return status === "done" || status === "failed" || status === "cancelled" || status === "queued-timeout"
}

/** How long a state that can still change passes for the present. */
export const FRESH_MS = 30_000
const SOON_MS = 3000
const LATER_MS = 10_000
const SOON_FOR_MS = 60_000
const WATCH_FOR_MS = 30 * 60_000
const TRIES = 3
// A host may leave a call without an answer.
const ANSWER_MS = 20_000

export interface WatchDeps {
  read: () => Promise<RunState | undefined>
  show: (state: RunState) => void
  /** Watching ended before the run did. */
  lost: () => void
  now: () => number
  after: (ms: number, run: () => void) => () => void
  hidden: () => boolean
  onVisibility: (changed: () => void) => () => void
}

export interface Watch {
  /** A state from elsewhere, such as Stop: what is still on its way is older than it. */
  accept: (state: RunState) => void
  close: () => void
}

/** Reads a run again until it ends. Nothing is asked while the page is hidden; it asks at once when the page is back. */
export function watchRun(d: WatchDeps, first: number): Watch {
  const started = d.now()
  let turn = 0
  let failed = 0
  let closed = false
  let cancel: (() => void) | undefined
  let detach: (() => void) | undefined

  const close = () => {
    closed = true
    turn += 1
    cancel?.()
    detach?.()
  }
  const plan = (ms: number) => {
    cancel?.()
    cancel = undefined
    if (!closed && !d.hidden()) cancel = d.after(ms, check)
  }
  const next = () => {
    const spent = d.now() - started
    if (spent >= WATCH_FOR_MS) {
      close()
      d.lost()
    } else plan(spent < SOON_FOR_MS && failed === 0 ? SOON_MS : LATER_MS)
  }
  const take = (state: RunState) => {
    failed = 0
    d.show(state)
    if (isOver(state.view.status)) close()
    else next()
  }
  const check = () => {
    cancel = undefined
    turn += 1
    const mine = turn
    const answered = (state: RunState | undefined) => {
      if (closed || mine !== turn) return
      turn += 1
      if (state) {
        take(state)
        return
      }
      failed += 1
      if (failed >= TRIES) {
        close()
        d.lost()
      } else next()
    }
    cancel = d.after(ANSWER_MS, () => answered(undefined))
    d.read().then(answered, () => answered(undefined))
  }
  detach = d.onVisibility(() => {
    if (d.hidden()) {
      cancel?.()
      cancel = undefined
    } else plan(0)
  })
  plan(first)

  return {
    close,
    accept: (state) => {
      if (closed) return
      turn += 1
      take(state)
    },
  }
}

/** For the model. A run that ended before Stop reached it was not stopped by anyone. */
export function stopNote(view: RunView): string | undefined {
  return view.status === "cancelled" ? `The owner stopped the run ${view.run} (${view.ref}) from its card.` : undefined
}

export function firstLook(view: RunView, nowMs: number): number {
  return Math.abs(nowMs - view.readAt * 1000) < SOON_MS ? SOON_MS : 0
}
