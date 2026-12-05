import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { Pill } from "../tag"
import type { TaskStatus, TaskStatusLabels } from "./task-format"

const tones = {
  queued: "neutral",
  running: "agent",
  waiting: "warn",
  done: "ok",
  failed: "danger",
  cancelled: "outline",
  skipped: "neutral",
} as const

export interface TaskStatusPillProps extends Omit<ComponentProps<"span">, "children"> {
  status: TaskStatus
  label?: string
  statusLabels?: Partial<TaskStatusLabels>
  size?: "sm" | "md"
}

export interface TaskStatusPillLabels {
  statusLabels: TaskStatusLabels
}

export const taskStatusPillLabels: TaskStatusPillLabels = {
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

function TaskStatusPill({ status, label, statusLabels, size = "md", className, ...props }: TaskStatusPillProps) {
  const text = label ?? statusLabels?.[status] ?? taskStatusPillLabels.statusLabels[status] ?? status
  return (
    <Pill
      data-slot="task-status-pill"
      data-status={status}
      tone={tones[status] ?? "neutral"}
      size={size}
      live={status === "running"}
      title={text}
      className={cn("max-w-full", className)}
      {...props}
    >
      {text}
    </Pill>
  )
}

export { TaskStatusPill }
