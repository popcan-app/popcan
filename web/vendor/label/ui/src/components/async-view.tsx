import type { ComponentProps, ReactNode } from "react"
import { cn } from "../lib/utils"
import { Skeleton } from "./skeleton"

export type AsyncStatus = "loading" | "error" | "empty" | "ready"

export interface AsyncViewProps extends ComponentProps<"div"> {
  status: AsyncStatus
  loading?: ReactNode
  error?: ReactNode
  empty?: ReactNode
  loadingLabel?: string
}

export interface AsyncViewLabels {
  loadingLabel: string
}

export const asyncViewLabels: AsyncViewLabels = {
  loadingLabel: "Loading",
}

const defaultLoading = (
  <div className="grid gap-2 p-1">
    <Skeleton className="w-2/3" />
    <Skeleton />
    <Skeleton className="w-5/6" />
  </div>
)

function AsyncView({
  status,
  loading = defaultLoading,
  error,
  empty,
  loadingLabel = asyncViewLabels.loadingLabel,
  className,
  children,
  ...props
}: AsyncViewProps) {
  const content = { loading, error, empty, ready: children }[status]
  return (
    <div
      data-slot="async-view"
      data-status={status}
      aria-busy={status === "loading" || undefined}
      className={cn("min-w-0", className)}
      {...props}
    >
      <span className="sr-only" aria-live="polite">
        {status === "loading" ? loadingLabel : ""}
      </span>
      {content}
    </div>
  )
}

export { AsyncView }
