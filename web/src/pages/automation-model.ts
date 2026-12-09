import type { DiffLine, RunStep } from "@popcan/ui"
import type { Holdings, RepairItem, SkillRun, TraceRecord } from "../api/api.gen"
import { type MessageKey, t } from "../i18n"

type Data = Record<string, unknown>

const str = (d: Data, k: string): string => {
  const v = d[k]
  return typeof v === "string" ? v : typeof v === "number" ? String(v) : ""
}

const dataOf = (r: TraceRecord): Data =>
  typeof r.data === "object" && r.data !== null && !Array.isArray(r.data) ? (r.data as Data) : {}

export function inRun(r: TraceRecord, run: SkillRun): boolean {
  const d = dataOf(r)
  if (typeof d.run === "string") return d.run === run.id
  const from = run.queuedAt * 1000
  const to = run.finishedAt ? (run.finishedAt + 1) * 1000 : Number.POSITIVE_INFINITY
  return r.at >= from && r.at < to
}

function flowDetail(d: Data): string {
  const head = [str(d, "endpoint") || str(d, "host"), str(d, "status")].filter(Boolean).join(" ")
  const resp = str(d, "resp")
  return resp ? `${head} → ${resp}` : head
}

function stepOf(r: TraceRecord): Omit<RunStep, "id" | "startedAt"> | undefined {
  const d = dataOf(r)
  const name = str(d, "name")
  switch (r.kind) {
    case "step":
      if (d.skipped === true) return { label: t("skillsp.trace.stepReplayed", { name }), status: "skipped" }
      if (d.ok === false) return { label: t("skillsp.trace.stepFailed", { name }), status: "failed" }
      return {
        label: t("skillsp.trace.step", { name }),
        status: "done",
        detail: d.effect === true ? t("skillsp.trace.effect") : undefined,
      }
    case "effect":
      return { label: t("skillsp.trace.effect"), status: "done" }
    case "checkpoint": {
      const where = str(d, "file") ? `${str(d, "file")}:${str(d, "line")}` : undefined
      return {
        label: t("skillsp.trace.checkpoint", { name }),
        status: d.ok === true ? "done" : d.soft === true ? "skipped" : "failed",
        detail: [str(d, "kind"), where].filter(Boolean).join(" ") || undefined,
        durationMs: typeof d.ms === "number" ? d.ms : undefined,
      }
    }
    case "failure": {
      const where = str(d, "file") ? `${str(d, "file")}:${str(d, "line")}` : ""
      return {
        label: t("skillsp.trace.failure", { message: str(d, "message") || str(d, "kind") }),
        status: "failed",
        detail: [str(d, "hint"), where].filter(Boolean).join(" · ") || undefined,
      }
    }
    case "flow":
      return {
        label: t("skillsp.trace.flow", { method: str(d, "method"), host: str(d, "host") }),
        status: Number(d.status) >= 400 ? "failed" : "done",
        detail: flowDetail(d),
      }
    case "signal":
      if (str(d, "event") === "claimed") return { label: t("skillsp.trace.signalClaimed"), status: "done" }
      return {
        label: t("skillsp.trace.signal", { kind: str(d, "kind"), channel: str(d, "channel") }),
        status: "done",
        detail: [str(d, "from"), str(d, "code")].filter(Boolean).join(" ") || undefined,
      }
    case "lease":
      return {
        label: t("skillsp.trace.lease", { event: str(d, "event") }),
        status: str(d, "event") === "lost" ? "failed" : "done",
        detail: str(d, "reason") || undefined,
      }
    case "action":
      return { label: t("skillsp.trace.action", { op: str(d, "op") }), status: "done" }
    case "tape":
      return { label: t("skillsp.trace.tape"), status: "done" }
    default:
      return { label: t("skillsp.trace.other", { kind: r.kind }), status: "done" }
  }
}

export function traceSteps(records: readonly TraceRecord[], run: SkillRun): RunStep[] {
  const out: RunStep[] = []
  for (const r of records) {
    if (!inRun(r, run)) continue
    const s = stepOf(r)
    if (s) out.push({ ...s, id: String(r.id), startedAt: r.at })
  }
  return out
}

export interface Holding {
  id: string
  label: string
  kind: string
  state: "using" | "paused" | "waiting"
  position?: number
}

export function holdersOf(h: Holdings | undefined, device: string, pkg: string): Holding[] {
  if (!h) return []
  const using: Holding[] = []
  const waiting: Holding[] = []
  for (const w of h.works) {
    const lease = w.leases.find((l) => l.device === device && l.apps.includes(pkg))
    if (lease) using.push({ id: w.id, label: w.label, kind: w.kind, state: lease.paused ? "paused" : "using" })
    else if (w.waiting?.need.some((l) => l.device === device && l.apps.includes(pkg)))
      waiting.push({ id: w.id, label: w.label, kind: w.kind, state: "waiting", position: w.waiting.position })
  }
  return [...using, ...waiting.toSorted((a, b) => (a.position ?? 0) - (b.position ?? 0))]
}

export function patchLines(patch: string): DiffLine[] {
  const out: DiffLine[] = []
  for (const line of patch.split("\n")) {
    if (line.startsWith("+++") || line.startsWith("---")) out.push({ kind: "context", text: line })
    else if (line.startsWith("+")) out.push({ kind: "add", text: line.slice(1) })
    else if (line.startsWith("-")) out.push({ kind: "remove", text: line.slice(1) })
    else out.push({ kind: "context", text: line.startsWith(" ") ? line.slice(1) : line })
  }
  return out
}

const OPTIONS = new Map<string, MessageKey>([
  ["Keep", "inbox.option.keep"],
  ["Revert", "inbox.option.revert"],
  ["Send to review", "inbox.option.review"],
  ["Discard", "inbox.option.discard"],
  ["Repair", "inbox.option.repair"],
  ["Leave it", "inbox.option.leave"],
])

export function optionLabel(value: string): string {
  const key = OPTIONS.get(value)
  return key ? t(key) : value
}

export interface Health {
  failing: string[]
  repair?: RepairItem
}

export function healthOf(runs: readonly SkillRun[], repairs: readonly RepairItem[]): Health {
  const last = new Map<string, SkillRun>()
  for (const r of runs) {
    if (r.status === "running" || r.status === "queued") continue
    const seen = last.get(r.function)
    if (!seen || r.queuedAt > seen.queuedAt) last.set(r.function, r)
  }
  const failing = [...last.values()]
    .filter((r) => r.status === "failed")
    .map((r) => r.function)
    .toSorted()
  return { failing, repair: repairs[0] }
}

export function failingNames(names: readonly (string | undefined)[]): string | undefined {
  const list = names.filter((n): n is string => !!n)
  return list.length ? list.join(", ") : undefined
}
