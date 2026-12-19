import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { Tooltip } from "../tooltip"
import { keepLast, summarizeTaskStatuses, type TaskStatusLabels, type TaskStatus } from "./task-format"

export interface RunStripRun {
  id: string
  status: TaskStatus
  label: string
}

const barTone: Record<TaskStatus, string> = {
  done: "h-full bg-ok",
  failed: "h-full bg-danger",
  running: "h-full bg-agent motion-safe:animate-pulse",
  waiting: "h-full bg-warn",
  queued: "h-1/2 bg-muted-foreground/40",
  cancelled: "h-1/2 bg-muted-foreground/40",
  skipped: "h-1/2 bg-border",
}

export interface RunStripProps extends Omit<ComponentProps<"div">, "children" | "onSelect"> {
  runs: readonly RunStripRun[]
  label: string
  maxRuns?: number
  selectedId?: string
  onSelect?: (id: string) => void
  statusLabels?: Partial<TaskStatusLabels>
}

export interface RunStripLabels {
  statusLabels: TaskStatusLabels
}

export const runStripLabels: RunStripLabels = {
  statusLabels: {
    queued: "Queued",
    running: "Running",
    waiting: "Waiting for you",
    done: "Succeeded",
    failed: "Failed",
    cancelled: "Cancelled",
    skipped: "Skipped",
  },
}

function RunStrip({
  runs,
  label,
  maxRuns = 30,
  selectedId,
  onSelect,
  statusLabels,
  className,
  ...props
}: RunStripProps) {
  const { shown } = keepLast(runs, maxRuns, 30)
  const summary = summarizeTaskStatuses(
    shown.map((run) => run.status),
    { ...runStripLabels.statusLabels, ...statusLabels },
  )
  const name = summary ? `${label}: ${summary}` : label

  if (onSelect) {
    return (
      <div
        data-slot="run-strip"
        data-interactive=""
        role="group"
        aria-label={name}
        className={cn("inline-flex max-w-full min-w-0 items-end overflow-x-auto [scrollbar-width:none]", className)}
        {...props}
      >
        {shown.map((run) => (
          <Tooltip key={run.id} content={run.label}>
            <button
              type="button"
              data-slot="run-strip-run"
              data-status={run.status}
              aria-label={run.label}
              aria-pressed={selectedId === undefined ? undefined : selectedId === run.id}
              onClick={() => onSelect(run.id)}
              className="grid size-6 shrink-0 items-end justify-center rounded-xs pb-1 outline-hidden not-disabled:hover:bg-hover aria-pressed:bg-selected focus-visible:outline-2 focus-visible:outline-ring"
            >
              <span aria-hidden className="flex h-4 items-end">
                <span className={cn("block w-1.25 rounded-xs", barTone[run.status])} />
              </span>
            </button>
          </Tooltip>
        ))}
      </div>
    )
  }

  return (
    <div
      data-slot="run-strip"
      role="img"
      aria-label={name}
      title={name}
      className={cn("inline-flex h-4 max-w-full min-w-0 items-end gap-0.5 overflow-hidden", className)}
      {...props}
    >
      {shown.map((run) => (
        <span
          key={run.id}
          data-slot="run-strip-run"
          data-status={run.status}
          className={cn("block w-1.25 shrink-0 rounded-xs", barTone[run.status])}
        />
      ))}
    </div>
  )
}

export { RunStrip }
