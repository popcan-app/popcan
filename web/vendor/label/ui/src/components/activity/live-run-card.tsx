import { Sparkles, Square } from "lucide-react"
import { AnimatePresence, motion } from "motion/react"
import { useEffect, useId, useRef, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { duration, spring } from "../../motion/tokens"
import { Button, IconButton } from "../button"
import { Progress } from "../meter"
import { capItems, stepPosition } from "./activity-format"

export interface LiveRunStep {
  id: string
  label: string
  detail?: string
}

export type LiveRunStatus = "live" | "done" | "failed" | "stopped"

export interface LiveRunApp {
  name: string
  icon?: ReactNode
}

const statusTone = {
  live: { dot: "bg-agent motion-safe:animate-pulse", text: "text-agent" },
  done: { dot: "bg-ok", text: "text-ok" },
  failed: { dot: "bg-danger", text: "text-danger" },
  stopped: { dot: "bg-muted-foreground", text: "text-muted-foreground" },
} as const

type StepState = "done" | "now" | "failed"

function stepStateFor(index: number, last: number, status: LiveRunStatus): StepState {
  if (index < last) return "done"
  if (status === "live") return "now"
  if (status === "failed") return "failed"
  return "done"
}

const markers = {
  done: "size-1.5 bg-ok",
  now: "size-2 bg-agent ring-3 ring-agent/25",
  failed: "size-1.5 bg-danger",
} as const

export interface LiveRunCardProps extends Omit<ComponentProps<"article">, "children"> {
  skill: string
  agent: string
  device: string
  app?: LiveRunApp
  appPrefix?: string
  steps: readonly LiveRunStep[]
  totalSteps?: number
  status?: LiveRunStatus
  maxSteps?: number
  statusLabels?: Partial<Record<LiveRunStatus, string>>
  earlierLabel?: (count: number) => string
  stepCountLabel?: (current: number, total: number | null) => string
  failedStepLabel?: string
  onWatch?: () => void
  watchLabel?: string
  onStop?: () => void
  stopLabel?: string
  stopping?: boolean
}

export interface LiveRunCardLabels {
  appPrefix: string
  statusLabels: Record<LiveRunStatus, string>
  earlierLabel: (count: number) => string
  stepCountLabel: (current: number, total: number | null) => string
  failedStepLabel: string
  watchLabel: string
  stopLabel: string
}

export const liveRunCardLabels: LiveRunCardLabels = {
  appPrefix: "in",
  statusLabels: { live: "Live", done: "Done", failed: "Failed", stopped: "Stopped" },
  earlierLabel: (count) => (count === 1 ? "1 earlier step" : `${count} earlier steps`),
  stepCountLabel: (current, total) => (total === null ? `Step ${current}` : `Step ${current} of ${total}`),
  failedStepLabel: "Failed",
  watchLabel: "Watch",
  stopLabel: "Stop",
}

function LiveRunCard({
  skill,
  agent,
  device,
  app,
  appPrefix = liveRunCardLabels.appPrefix,
  steps,
  totalSteps,
  status = "live",
  maxSteps = 8,
  statusLabels,
  earlierLabel = liveRunCardLabels.earlierLabel,
  stepCountLabel = liveRunCardLabels.stepCountLabel,
  failedStepLabel = liveRunCardLabels.failedStepLabel,
  onWatch,
  watchLabel = liveRunCardLabels.watchLabel,
  onStop,
  stopLabel = liveRunCardLabels.stopLabel,
  stopping = false,
  className,
  ...props
}: LiveRunCardProps) {
  const titleId = useId()
  const timeline = useRef<HTMLOListElement>(null)
  const { shown, hidden } = capItems(steps, maxSteps, 8)
  const position = stepPosition(steps.length, totalSteps)
  const label = { ...liveRunCardLabels.statusLabels, ...statusLabels }[status]
  const tone = statusTone[status]
  const lastId = shown.at(-1)?.id

  useEffect(() => {
    const element = timeline.current
    if (element && lastId !== undefined) element.scrollTop = element.scrollHeight
  }, [lastId])

  return (
    <article
      data-slot="live-run-card"
      data-status={status}
      aria-labelledby={titleId}
      className={cn(
        "relative min-w-0 rounded-xl bg-surface/90 px-2.5 pt-2.5 pb-2.25 text-foreground shadow-raised inset-ring inset-ring-border/70 backdrop-blur-glass backdrop-saturate-150",
        className,
      )}
      {...props}
    >
      <div data-slot="live-run-card-header" className="flex min-w-0 items-center gap-2">
        <span
          aria-hidden
          className="squircle grid size-7 shrink-0 place-items-center rounded-lg bg-agent text-agent-foreground [&_svg]:size-4"
        >
          <Sparkles />
        </span>
        <span className="grid min-w-0 flex-1 leading-tight">
          <span id={titleId} className="truncate text-sm font-semibold" dir="auto" title={skill}>
            {skill}
          </span>
          <span className="truncate text-2xs text-muted-foreground" title={`${agent} · ${device}`}>
            <bdi>{agent}</bdi> · <bdi>{device}</bdi>
          </span>
        </span>
        <span
          data-slot="live-run-card-status"
          className={cn("inline-flex shrink-0 items-center gap-1.25 text-2xs font-semibold", tone.text)}
        >
          <span aria-hidden className={cn("size-1.5 shrink-0 rounded-full", tone.dot)} />
          {label}
        </span>
      </div>
      {app && (
        <div
          data-slot="live-run-card-app"
          className="mt-2 mb-0.5 flex min-h-5 min-w-0 items-center gap-1.5 text-2xs text-muted-foreground"
        >
          {app.icon && (
            <span
              aria-hidden
              className="squircle grid size-5 shrink-0 place-items-center overflow-hidden rounded-sm bg-surface-2 text-muted-foreground [&_svg]:size-3.5"
            >
              {app.icon}
            </span>
          )}
          <span className="min-w-0 truncate">
            {appPrefix}{" "}
            <bdi className="font-medium text-foreground" title={app.name}>
              {app.name}
            </bdi>
          </span>
        </div>
      )}
      {hidden > 0 && (
        <p data-slot="live-run-card-earlier" className="sr-only">
          {earlierLabel(hidden)}
        </p>
      )}
      {shown.length > 0 && (
        <ol
          ref={timeline}
          data-slot="live-run-card-steps"
          className="mt-1 mb-1.5 grid h-21 min-w-0 content-start overflow-hidden pt-7.5 [mask-image:linear-gradient(transparent,var(--color-foreground)_22px)] motion-safe:scroll-smooth"
        >
          <AnimatePresence initial={false}>
            {shown.map((step, index) => {
              const state = stepStateFor(index, shown.length - 1, status)
              return (
                <motion.li
                  key={step.id}
                  layout="position"
                  data-slot="live-run-step"
                  data-state={state}
                  aria-current={state === "now" ? "step" : undefined}
                  initial={{ opacity: 0, y: 8 }}
                  animate={{ opacity: 1, y: 0 }}
                  exit={{ opacity: 0, transition: { duration: duration.fast } }}
                  transition={spring.enter}
                  className={cn(
                    "grid min-w-0 grid-cols-[0.875rem_minmax(0,1fr)] items-start gap-x-2 py-0.75 text-xs",
                    state === "now" ? "text-foreground" : "text-muted-foreground",
                  )}
                >
                  <span aria-hidden className="grid h-4.25 place-items-center">
                    <span className={cn("rounded-full", markers[state])} />
                  </span>
                  <span className="min-w-0 truncate" dir="auto" title={step.label}>
                    {step.label}
                    {state === "failed" && <span className="sr-only">, {failedStepLabel}</span>}
                  </span>
                  {state === "now" && step.detail && (
                    <code
                      dir="auto"
                      className="col-start-2 min-w-0 truncate font-mono text-2xs text-agent"
                      title={step.detail}
                    >
                      {step.detail}
                    </code>
                  )}
                </motion.li>
              )
            })}
          </AnimatePresence>
        </ol>
      )}
      <div
        data-slot="live-run-card-footer"
        className={cn(
          "flex min-w-0 items-center gap-2 text-2xs whitespace-nowrap text-muted-foreground tabular-nums",
          shown.length === 0 && "mt-2",
        )}
      >
        <span role="status" className="shrink-0">
          {stepCountLabel(position.current, position.total)}
        </span>
        {position.total === null ? (
          <span className="min-w-0 flex-1" />
        ) : (
          <Progress
            className="min-w-0 flex-1"
            tone={status === "failed" ? "danger" : status === "done" ? "ok" : "agent"}
            value={position.current}
            max={position.total}
            label={stepCountLabel(position.current, position.total)}
          />
        )}
        {onWatch && (
          <Button variant="ghost" size="sm" onClick={onWatch}>
            {watchLabel}
          </Button>
        )}
        {onStop && status === "live" && (
          <IconButton label={stopLabel} size="sm" variant="danger-ghost" loading={stopping} onClick={onStop}>
            {stopping ? null : <Square />}
          </IconButton>
        )}
      </div>
    </article>
  )
}

export { LiveRunCard }
