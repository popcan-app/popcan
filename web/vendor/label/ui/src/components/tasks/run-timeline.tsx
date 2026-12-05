import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { formatRunClock, formatRunDuration, runIsoTime, keepLast } from "./task-format"

export type RunStepStatus = "done" | "current" | "failed" | "pending" | "skipped"

export interface RunStep {
  id: string
  label: string
  detail?: string
  status: RunStepStatus
  startedAt?: number
  durationMs?: number
}

const markers: Record<RunStepStatus, string> = {
  done: "size-1.5 bg-ok",
  current: "size-2 bg-agent ring-3 ring-agent/25",
  failed: "size-1.5 bg-danger",
  pending: "size-1.5 bg-current opacity-50",
  skipped: "size-1.5 bg-border",
}

export interface RunTimelineProps extends Omit<ComponentProps<"ol">, "children"> {
  steps: readonly RunStep[]
  offsetMinutes?: number
  maxSteps?: number
  statusLabels?: Partial<Record<RunStepStatus, string>>
  hiddenText?: (count: number) => string
  emptyText?: string
}

export interface RunTimelineLabels {
  statusLabels: Record<RunStepStatus, string>
  hiddenText: (count: number) => string
}

export const runTimelineLabels: RunTimelineLabels = {
  statusLabels: {
    done: "Done",
    current: "In progress",
    failed: "Failed",
    pending: "Not started",
    skipped: "Skipped",
  },
  hiddenText: (count) => (count === 1 ? "1 earlier step" : `${count} earlier steps`),
}

function RunTimeline({
  steps,
  offsetMinutes = 0,
  maxSteps = 50,
  statusLabels,
  hiddenText = runTimelineLabels.hiddenText,
  emptyText,
  className,
  ...props
}: RunTimelineProps) {
  const labels = { ...runTimelineLabels.statusLabels, ...statusLabels }
  const { shown, hidden } = keepLast(steps, maxSteps, 50)

  if (steps.length === 0 && emptyText) {
    return (
      <p data-slot="run-timeline-empty" className={cn("min-w-0 text-sm text-muted-foreground", className)}>
        {emptyText}
      </p>
    )
  }

  return (
    <ol data-slot="run-timeline" className={cn("grid min-w-0", className)} {...props}>
      {hidden > 0 && (
        <li data-slot="run-timeline-hidden" className="ps-5.5 pb-1 text-xs text-muted-foreground tabular-nums">
          {hiddenText(hidden)}
        </li>
      )}
      {shown.map((step) => {
        const iso = step.startedAt === undefined ? undefined : runIsoTime(step.startedAt)
        return (
          <li
            key={step.id}
            data-slot="run-timeline-step"
            data-status={step.status}
            aria-current={step.status === "current" ? "step" : undefined}
            className={cn(
              "grid min-w-0 grid-cols-[0.875rem_minmax(0,1fr)_auto] items-start gap-x-2 py-1.25 text-xs",
              step.status === "current" ? "text-foreground" : "text-muted-foreground",
            )}
          >
            <span aria-hidden className="grid h-4.25 place-items-center">
              <span className={cn("block rounded-full", markers[step.status])} />
            </span>
            <span className="grid min-w-0">
              <span className="min-w-0 [overflow-wrap:anywhere]" dir="auto">
                <span className="sr-only">{labels[step.status]}: </span>
                {step.label}
              </span>
              {step.detail && (
                <code className="block min-w-0 truncate font-mono text-2xs text-agent" title={step.detail} dir="ltr">
                  {step.detail}
                </code>
              )}
            </span>
            {(iso || step.durationMs !== undefined) && (
              <span className="grid justify-items-end gap-0.5 text-2xs text-muted-foreground tabular-nums">
                {iso && step.startedAt !== undefined && (
                  <time dateTime={iso}>{formatRunClock(step.startedAt, offsetMinutes)}</time>
                )}
                {step.durationMs !== undefined && <span>{formatRunDuration(step.durationMs)}</span>}
              </span>
            )}
          </li>
        )
      })}
    </ol>
  )
}

export { RunTimeline }
