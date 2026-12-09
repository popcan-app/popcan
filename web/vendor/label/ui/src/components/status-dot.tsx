import type { ComponentProps, ReactNode } from "react"
import { cn } from "../lib/utils"

const statuses = {
  ok: "size-1.75 bg-ok",
  busy: "size-1.5 bg-agent animate-live-pulse",
  warn: "size-1.75 bg-warn",
  error: "size-1.75 bg-danger",
  off: "size-1.75 bg-muted-foreground",
} as const

export type Status = keyof typeof statuses

export interface StatusDotProps extends Omit<ComponentProps<"span">, "children"> {
  status: Status
  label: string | null
}

function StatusDot({ status, label, className, ...props }: StatusDotProps) {
  return (
    <span
      data-slot="status-dot"
      data-status={status}
      role={label === null ? undefined : "img"}
      aria-label={label ?? undefined}
      aria-hidden={label === null || undefined}
      title={label ?? undefined}
      className={cn("inline-block shrink-0 rounded-full", statuses[status], className)}
      {...props}
    />
  )
}

const textTones: Record<Status, string> = {
  ok: "text-ok",
  busy: "text-agent",
  warn: "text-warn",
  error: "text-danger",
  off: "text-muted-foreground",
}

export interface StatusLabelProps extends Omit<ComponentProps<"span">, "children"> {
  status: Status
  toned?: boolean
  children: ReactNode
}

function StatusLabel({ status, toned = false, className, children, ...props }: StatusLabelProps) {
  return (
    <span
      data-slot="status-label"
      data-status={status}
      className={cn("inline-flex max-w-full min-w-0 items-center gap-1.5", toned && textTones[status], className)}
      {...props}
    >
      <StatusDot status={status} label={null} />
      <span data-slot="status-label-text" dir="auto" className="min-w-0 truncate">
        {children}
      </span>
    </span>
  )
}

export { StatusDot, StatusLabel }
