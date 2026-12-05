import { RotateCw, TriangleAlert } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../lib/utils"
import { Button } from "./button"

export interface LoadErrorProps extends Omit<ComponentProps<"div">, "title"> {
  title?: ReactNode
  description?: ReactNode
  onRetry?: () => void
  retryLabel?: string
  retrying?: boolean
}

export interface LoadErrorLabels {
  title: string
  retryLabel: string
}

export const loadErrorLabels: LoadErrorLabels = {
  title: "Couldn't load this",
  retryLabel: "Try again",
}

function LoadError({
  title = loadErrorLabels.title,
  description,
  onRetry,
  retryLabel = loadErrorLabels.retryLabel,
  retrying = false,
  className,
  ...props
}: LoadErrorProps) {
  return (
    <div
      data-slot="load-error"
      role="alert"
      className={cn(
        "flex min-w-0 flex-wrap items-start gap-3 rounded-2xl bg-[color-mix(in_oklab,var(--color-warn)_8%,var(--color-surface))] px-3.5 py-3 text-body inset-ring inset-ring-warn/22",
        className,
      )}
      {...props}
    >
      <span
        data-slot="load-error-icon"
        aria-hidden
        className="grid size-7.5 shrink-0 place-items-center rounded-lg-plus bg-warn/16 text-warn [&_svg]:size-4"
      >
        <TriangleAlert />
      </span>
      <div data-slot="load-error-text" className="min-w-0 flex-1 basis-40 pt-px [overflow-wrap:anywhere]">
        <p data-slot="load-error-title" dir="auto" className="mb-0.5 font-semibold">
          {title}
        </p>
        {description && (
          <p
            data-slot="load-error-description"
            dir="auto"
            className="leading-[1.45] text-[color-mix(in_oklab,var(--color-foreground)_80%,var(--color-warn))]"
          >
            {description}
          </p>
        )}
      </div>
      {onRetry && (
        <Button size="sm" className="ms-auto self-center" onClick={onRetry} loading={retrying}>
          {!retrying && <RotateCw aria-hidden />}
          {retryLabel}
        </Button>
      )}
    </div>
  )
}

export { LoadError }
