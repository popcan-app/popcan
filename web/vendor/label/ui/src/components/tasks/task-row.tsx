import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { Tag } from "../tag"
import type { TaskStatus } from "./task-format"
import { TaskKindIcon, type TaskKind } from "./task-kind"
import { TaskStatusPill } from "./task-status"

export interface TaskRowProps extends Omit<ComponentProps<"button">, "children"> {
  name: string
  kind: TaskKind
  schedule?: string
  next?: string
  status?: TaskStatus
  statusLabel?: string
  enabled?: boolean
  offLabel?: string
  selected?: boolean
}

export interface TaskRowLabels {
  offLabel: string
}

export const taskRowLabels: TaskRowLabels = {
  offLabel: "Off",
}

function TaskRow({
  name,
  kind,
  schedule,
  next,
  status,
  statusLabel,
  enabled = true,
  offLabel = taskRowLabels.offLabel,
  selected = false,
  className,
  type = "button",
  ...props
}: TaskRowProps) {
  return (
    <button
      data-slot="task-row"
      data-kind={kind}
      data-state={selected ? "selected" : undefined}
      aria-current={selected ? "true" : undefined}
      type={type}
      className={cn(
        "flex min-h-13 w-full min-w-0 items-center gap-2.5 rounded-lg px-2 py-1.5 text-start outline-hidden",
        "not-disabled:hover:bg-hover data-[state=selected]:bg-selected disabled:opacity-45",
        "focus-visible:outline-2 focus-visible:outline-ring",
        className,
      )}
      {...props}
    >
      <TaskKindIcon kind={kind} />
      <span className="grid min-w-0 flex-1 leading-tight">
        <span data-slot="task-row-name" className="truncate text-sm font-medium" title={name} dir="auto">
          {name}
        </span>
        {schedule && (
          <span
            data-slot="task-row-schedule"
            className="truncate text-2xs text-muted-foreground"
            title={schedule}
            dir="auto"
          >
            {schedule}
          </span>
        )}
      </span>
      <span className="grid max-w-[45%] min-w-0 shrink-0 justify-items-end gap-0.75">
        {next && (
          <span
            data-slot="task-row-next"
            className="max-w-full truncate text-2xs text-muted-foreground tabular-nums"
            title={next}
          >
            {next}
          </span>
        )}
        {!enabled ? <Tag>{offLabel}</Tag> : status && <TaskStatusPill status={status} label={statusLabel} />}
      </span>
    </button>
  )
}

export { TaskRow }
