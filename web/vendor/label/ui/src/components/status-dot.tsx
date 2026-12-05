import type { ComponentProps } from "react"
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

export { StatusDot }
