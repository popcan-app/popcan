import { Button, RunTimeline, Tag, type RunStep } from "@popcan/ui"
import { useEffect, useEffectEvent, useMemo, useRef, useState } from "react"
import { t, type MessageKey } from "../i18n"
import { dateTime } from "../lib/format"
import { useNow } from "../lib/use-now"
import { AsOf, CardLink } from "./card-link"
import { picture, type CardProps } from "./card-props"
import {
  FRESH_MS,
  RUN_READ,
  RUN_STOP,
  firstLook,
  isOver,
  readResult,
  readRun,
  watchRun,
  type RunState,
  type RunStatus,
  type RunView,
  type Watch,
} from "./run-model"
import { Unreadable } from "./unreadable"

const MAX_REASON = 300

const statusText: Record<RunStatus, MessageKey> = {
  queued: "cards.run.status.queued",
  running: "cards.run.status.running",
  waiting: "cards.run.status.waiting",
  continued: "cards.run.status.continued",
  done: "cards.run.status.done",
  failed: "cards.run.status.failed",
  cancelled: "cards.run.status.stopped",
  "queued-timeout": "cards.run.status.neverStarted",
}

const tones = {
  queued: "neutral",
  running: "agent",
  waiting: "warn",
  continued: "neutral",
  done: "ok",
  failed: "danger",
  cancelled: "neutral",
  "queued-timeout": "danger",
} as const

const stepLabels = {
  done: t("ui.runTimeline.statusLabels.done"),
  current: t("ui.runTimeline.statusLabels.current"),
  failed: t("ui.runTimeline.statusLabels.failed"),
  pending: t("ui.runTimeline.statusLabels.pending"),
  skipped: t("ui.runTimeline.statusLabels.skipped"),
}

function duration(seconds: number): string {
  const h = Math.floor(seconds / 3600)
  const m = Math.floor((seconds % 3600) / 60)
  const s = seconds % 60
  return [h && `${h}h`, (h || m) && `${m}m`, !h && `${s}s`].filter(Boolean).join(" ")
}

export function timeline(view: RunView): RunStep[] {
  return view.steps.map((s, i) => ({
    id: String(view.earlier + i),
    label: s.label,
    startedAt: s.at ? s.at * 1000 : undefined,
    status:
      i < view.steps.length - 1 || view.status === "done"
        ? "done"
        : view.status === "failed"
          ? "failed"
          : view.status === "running"
            ? "current"
            : "done",
  }))
}

interface RunBodyProps extends Pick<CardProps, "open" | "panel"> {
  state: RunState
  fresh: boolean
}

export function RunBody({ state: { view, picture: shot }, fresh, open, panel }: RunBodyProps) {
  const over = isOver(view.status)
  const last = view.steps.at(-1)
  return (
    <>
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <h3 dir="auto" className="min-w-0 flex-1 font-mono text-sm font-semibold [overflow-wrap:anywhere]">
          {view.ref}
        </h3>
        <Tag tone={over || fresh ? tones[view.status] : "neutral"}>{t(statusText[view.status])}</Tag>
      </div>
      {view.ranSeconds > 0 && (
        <p className="text-xs text-muted-foreground tabular-nums">
          {t("cards.run.ran", { time: duration(view.ranSeconds) })}
          {over && view.finishedAt > 0 && ` · ${dateTime(view.finishedAt)}`}
        </p>
      )}
      <div className={shot ? "grid min-w-0 gap-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,11rem)]" : "grid min-w-0 gap-3"}>
        <div className="grid min-w-0 content-start gap-3">
          {view.earlier > 0 && (
            <p className="text-xs text-muted-foreground tabular-nums">
              {t("ui.runTimeline.hiddenText", { count: view.earlier })}
            </p>
          )}
          <RunTimeline
            steps={timeline(view)}
            statusLabels={stepLabels}
            offsetMinutes={last ? -new Date(last.at * 1000).getTimezoneOffset() : 0}
            emptyText={t("cards.run.noSteps")}
          />
        </div>
        {shot && (
          <figure className="grid min-w-0 content-start gap-1">
            <img src={shot} alt={t("cards.run.picture")} className="max-h-96 max-w-full rounded-lg object-contain" />
            <figcaption className="text-xs text-muted-foreground">{t("cards.run.pictureNote")}</figcaption>
          </figure>
        )}
      </div>
      {view.status === "waiting" && (
        <div className="grid min-w-0 gap-2">
          {view.requests.length === 0 && <p className="text-sm">{t("cards.run.waits")}</p>}
          {view.requests.map((q) => (
            <div key={q.id} className="grid min-w-0 gap-1.5">
              <p dir="auto" className="min-w-0 border-s-2 border-border ps-2.5 text-sm [overflow-wrap:anywhere]">
                {q.title}
              </p>
              <CardLink link={q.link} open={open} panel={panel}>
                {t("cards.open")}
              </CardLink>
            </div>
          ))}
        </div>
      )}
      {view.error && (
        <p dir="auto" className="min-w-0 text-sm whitespace-pre-wrap text-danger [overflow-wrap:anywhere]">
          {view.error}
        </p>
      )}
      {view.result && (
        <div className="grid min-w-0 gap-1">
          <p className="text-xs text-muted-foreground">{t("cards.run.result")}</p>
          <pre
            dir="auto"
            className="max-h-60 min-w-0 overflow-auto rounded-lg bg-muted p-2.5 font-mono text-xs whitespace-pre-wrap [overflow-wrap:anywhere]"
          >
            {view.result}
          </pre>
          {view.cut && <p className="text-xs text-muted-foreground">{t("cards.run.cut")}</p>}
        </div>
      )}
      {!over && !fresh && <AsOf at={view.readAt} />}
    </>
  )
}

const page = {
  now: () => Date.now(),
  after: (ms: number, run: () => void) => {
    const id = setTimeout(run, ms)
    return () => clearTimeout(id)
  },
  hidden: () => document.visibilityState === "hidden",
  onVisibility: (changed: () => void) => {
    document.addEventListener("visibilitychange", changed)
    return () => document.removeEventListener("visibilitychange", changed)
  },
}

interface LiveProps extends Pick<CardProps, "call" | "note" | "open" | "panel"> {
  first: RunState
}

function Live({ first, call, note, open, panel }: LiveProps) {
  const now = useNow(5000)
  const [state, setState] = useState(first)
  const [seen, setSeen] = useState(first.view.readAt * 1000)
  const [lost, setLost] = useState(false)
  const [stopping, setStopping] = useState(false)
  const [error, setError] = useState<string>()
  const watch = useRef<Watch>(undefined)
  const { run } = first.view
  const over = isOver(state.view.status)
  const canCall = call !== undefined

  const ask = async (tool: string) => (call ? readResult(await call(tool, { run })) : undefined)
  const read = useEffectEvent(() => ask(RUN_READ))
  const delay = useEffectEvent(() => firstLook(state.view, Date.now()))
  const show = (next: RunState) => {
    setState(next)
    setSeen(Date.now())
  }
  const shown = useEffectEvent(show)

  useEffect(() => {
    if (!canCall || over || lost) return undefined
    const w = watchRun({ ...page, read: () => read(), show: (s) => shown(s), lost: () => setLost(true) }, delay())
    watch.current = w
    return () => w.close()
  }, [canCall, over, lost])

  const stop = () => {
    if (stopping) return
    setStopping(true)
    setError(undefined)
    ask(RUN_STOP)
      .then((next) => {
        if (!next) throw new Error(t("cards.unreadable"))
        watch.current?.accept(next)
        show(next)
        note?.(`The owner stopped the run ${run} (${first.view.ref}) from its card.`)
      })
      .catch((err: unknown) => {
        const reason = err instanceof Error ? err.message : String(err)
        setError(t("cards.run.stopFailed", { reason: reason.slice(0, MAX_REASON) }))
      })
      .finally(() => setStopping(false))
  }

  return (
    <section className="grid min-w-0 gap-3 p-3" aria-label={t("cards.run.title", { name: state.view.ref })}>
      <RunBody state={state} fresh={Math.abs(now - seen) < FRESH_MS} open={open} panel={panel} />
      {error && (
        <p role="alert" dir="auto" className="min-w-0 text-sm text-danger [overflow-wrap:anywhere]">
          {error}
        </p>
      )}
      {!over && lost && <p className="text-sm text-muted-foreground">{t("cards.run.lost")}</p>}
      {!over && canCall && (state.view.canStop || lost) && (
        <div className="flex min-w-0 flex-wrap gap-2">
          {state.view.canStop && (
            <Button loading={stopping} onClick={stop}>
              {t("common.action.stop")}
            </Button>
          )}
          {lost && <Button onClick={() => setLost(false)}>{t("cards.run.again")}</Button>}
        </div>
      )}
    </section>
  )
}

/** A skill's run as it goes. It reads itself again until the run ends, and says when its state is from if it cannot. */
export function RunCard({ data, images, call, note, open, panel }: CardProps) {
  const first = useMemo(() => {
    const view = readRun(data)
    return view && { view, picture: picture(images?.screen) }
  }, [data, images])
  if (!first) return <Unreadable />
  return (
    <Live
      key={`${first.view.run} ${first.view.readAt}`}
      first={first}
      call={call}
      note={note}
      open={open}
      panel={panel}
    />
  )
}
