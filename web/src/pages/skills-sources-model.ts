import type { TagProps } from "@popcan/ui"
import type { SourceStatus } from "../api/api.gen"
import { ApiError } from "../api/request"
import { type MessageKey, t } from "../i18n"
import { clock, dateTime } from "../lib/format"
import { skillError } from "./skills-model"
import { describeEvery, everyDraft } from "./tasks-model"

type State = SourceStatus["state"]
type Reason = NonNullable<SourceStatus["reason"]>

const states: Readonly<Record<State, { label: MessageKey; tone?: TagProps["tone"] }>> = {
  waiting: { label: "skillsp.sources.state.waiting" },
  fresh: { label: "skillsp.sources.state.fresh", tone: "ok" },
  stale: { label: "skillsp.sources.state.stale", tone: "warn" },
  offline: { label: "skillsp.sources.state.offline", tone: "warn" },
  broken: { label: "skillsp.sources.state.broken", tone: "danger" },
  repairing: { label: "skillsp.sources.state.repairing", tone: "agent" },
}

const reasons: Readonly<Record<Reason, MessageKey>> = {
  unreachable: "skillsp.sources.error.unreachable",
  owner: "skillsp.sources.error.owner",
  "not-started": "skillsp.sources.error.notStarted",
  "too-large": "skillsp.sources.error.tooLarge",
  timeout: "skillsp.sources.error.timeout",
  unexpected: "skillsp.sources.error.unexpected",
  code: "skillsp.sources.error.code",
}

export interface SourceLine {
  name: string
  state: string
  tone: TagProps["tone"]
  every: string
  last: string
  next: string
  error?: string
  canRun: boolean
}

const moment = (at: number, nowMs: number): string => {
  const sameDay = new Date(at * 1000).toDateString() === new Date(nowMs).toDateString()
  return sameDay ? clock(at) : dateTime(at)
}

function nextRun(s: SourceStatus, nowMs: number): string {
  if (s.running) return t("skillsp.sources.running")
  if (!s.nextAt) return t("skillsp.sources.notRunning")
  if (s.paused) return t("skillsp.sources.nextOnline")
  if (s.nextAt * 1000 <= nowMs) return t("skillsp.sources.nextSoon")
  return t("skillsp.sources.next", { time: moment(s.nextAt, nowMs) })
}

export function sourceLine(s: SourceStatus, nowMs: number): SourceLine {
  const state = states[s.state]
  return {
    name: s.source,
    state: t(state.label),
    tone: state.tone,
    every: describeEvery(everyDraft(s.every)),
    last: s.updatedAt ? t("skillsp.sources.last", { time: moment(s.updatedAt, nowMs) }) : t("skillsp.sources.never"),
    next: nextRun(s, nowMs),
    error: s.reason ? t(reasons[s.reason]) : undefined,
    canRun: s.canRun && !s.running,
  }
}

export function startError(err: unknown): string {
  if (err instanceof ApiError && err.status === 409) return t("skillsp.sources.start.conflict")
  if (err instanceof ApiError && err.status === 429) return t("skillsp.sources.start.full")
  return skillError(err)
}
