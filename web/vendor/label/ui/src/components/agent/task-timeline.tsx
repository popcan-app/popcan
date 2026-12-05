import { Check, Circle, LoaderCircle, Minus, X } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { capItems } from "../activity/activity-format"
import { ToolCall, type ToolCallData } from "./tool-call"

export type TaskStepStatus = "done" | "running" | "failed" | "pending" | "skipped"

export interface TaskStep {
  id: string
  title: string
  status: TaskStepStatus
  detail?: string
  time?: string
  error?: string
  tool?: ToolCallData
}

const markers = {
  done: { icon: <Check aria-hidden />, className: "bg-ok-soft text-ok" },
  running: {
    icon: <LoaderCircle aria-hidden className="motion-safe:animate-spin" />,
    className: "bg-agent-soft text-agent",
  },
  failed: { icon: <X aria-hidden />, className: "bg-danger-soft text-danger" },
  pending: { icon: <Circle aria-hidden />, className: "bg-muted text-muted-foreground" },
  skipped: { icon: <Minus aria-hidden />, className: "bg-muted text-muted-foreground" },
} as const

export interface TaskTimelineLabels {
  label: string
  earlierLabel: (count: number) => string
  statusLabels: Record<TaskStepStatus, string>
}

export const taskTimelineLabels: TaskTimelineLabels = {
  label: "Steps",
  earlierLabel: (count) => (count === 1 ? "1 earlier step" : `${count} earlier steps`),
  statusLabels: {
    done: "Done",
    running: "Running",
    failed: "Failed",
    pending: "Not started",
    skipped: "Skipped",
  },
}

export interface TaskTimelineProps extends Omit<ComponentProps<"div">, "children"> {
  steps: readonly TaskStep[]
  label?: string
  maxSteps?: number
  onShowEarlier?: () => void
  earlierLabel?: (count: number) => string
  statusLabels?: Partial<Record<TaskStepStatus, string>>
  empty?: ReactNode
}

function TaskTimeline({
  steps,
  label = taskTimelineLabels.label,
  maxSteps = 100,
  onShowEarlier,
  earlierLabel = taskTimelineLabels.earlierLabel,
  statusLabels,
  empty,
  className,
  ...props
}: TaskTimelineProps) {
  const { shown, hidden } = capItems(steps, maxSteps, 100)
  if (steps.length === 0)
    return empty ? (
      <div data-slot="task-timeline-empty" className={cn("min-w-0", className)} {...props}>
        {empty}
      </div>
    ) : null
  return (
    <div data-slot="task-timeline" className={cn("grid min-w-0 gap-1", className)} {...props}>
      {hidden > 0 && (
        <div className="flex min-w-0 items-center gap-2 ps-0.5 text-xs text-muted-foreground tabular-nums">
          {onShowEarlier ? (
            <Button data-slot="task-timeline-earlier" size="sm" variant="quiet" onClick={onShowEarlier}>
              {earlierLabel(hidden)}
            </Button>
          ) : (
            <span data-slot="task-timeline-earlier">{earlierLabel(hidden)}</span>
          )}
        </div>
      )}
      <ol aria-label={label} className="grid min-w-0">
        {shown.map((step, index) => {
          const marker = markers[step.status]
          const statusLabel = statusLabels?.[step.status] ?? taskTimelineLabels.statusLabels[step.status]
          const lastStep = index === shown.length - 1
          return (
            <li
              key={step.id}
              data-slot="task-step"
              data-status={step.status}
              aria-current={step.status === "running" ? "step" : undefined}
              className="relative grid min-w-0 grid-cols-[auto_minmax(0,1fr)] gap-x-2.5"
            >
              <span className="relative flex flex-col items-center">
                <span
                  className={cn(
                    "z-10 grid size-6 shrink-0 place-items-center rounded-full [&_svg]:size-3.5",
                    marker.className,
                  )}
                >
                  {marker.icon}
                </span>
                {!lastStep && <span aria-hidden className="w-px flex-1 bg-border" />}
              </span>
              <div className={cn("grid min-w-0 gap-1 pt-0.5", !lastStep && "pb-3")}>
                <div className="flex min-w-0 items-baseline gap-2">
                  <span
                    dir="auto"
                    className={cn(
                      "min-w-0 flex-1 text-sm [overflow-wrap:anywhere]",
                      step.status === "running" && "font-medium",
                      (step.status === "pending" || step.status === "skipped") && "text-muted-foreground",
                    )}
                  >
                    {step.title}
                    <span className="sr-only">{` · ${statusLabel}`}</span>
                  </span>
                  {step.time && (
                    <span className="shrink-0 text-2xs text-muted-foreground tabular-nums">{step.time}</span>
                  )}
                </div>
                {step.detail && (
                  <code
                    data-slot="task-step-detail"
                    dir="ltr"
                    title={step.detail}
                    className="min-w-0 truncate font-mono text-xs text-muted-foreground"
                  >
                    {step.detail}
                  </code>
                )}
                {step.error && (
                  <p
                    data-slot="task-step-error"
                    dir="auto"
                    className="min-w-0 text-xs whitespace-pre-wrap text-danger [overflow-wrap:anywhere]"
                  >
                    {step.error}
                  </p>
                )}
                {step.tool && <ToolCall {...step.tool} className="mt-0.5" />}
              </div>
            </li>
          )
        })}
      </ol>
    </div>
  )
}

export { TaskTimeline }
