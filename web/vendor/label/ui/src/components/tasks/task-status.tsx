import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { Pill } from "../tag"
import { defaultTaskStatusLabels, type TaskStatus } from "./task-format"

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
  size?: "sm" | "md"
}

function TaskStatusPill({ status, label, size = "md", className, ...props }: TaskStatusPillProps) {
  const text = label ?? defaultTaskStatusLabels[status] ?? status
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
