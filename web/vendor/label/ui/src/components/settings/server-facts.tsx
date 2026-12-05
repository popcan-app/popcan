import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { KeyValueGrid, type KeyValueGridItem } from "../data-display/key-value-grid"
import { LoadError } from "../load-error"
import { Skeleton } from "../skeleton"

export interface ServerFactsProps extends Omit<ComponentProps<"section">, "title"> {
  facts: readonly KeyValueGridItem[]
  name?: string
  status?: ReactNode
  action?: ReactNode
  label?: string
  loading?: boolean
  skeletonCount?: number
  error?: ReactNode
  onRetry?: () => void
  maxFacts?: number
}

export interface ServerFactsLabels {
  label: string
}

export const serverFactsLabels: ServerFactsLabels = {
  label: "Server",
}

function ServerFacts({
  facts,
  name,
  status,
  action,
  label = serverFactsLabels.label,
  loading = false,
  skeletonCount = 6,
  error,
  onRetry,
  maxFacts = 24,
  className,
  ...props
}: ServerFactsProps) {
  const nameId = useId()
  const skeletons = Array.from({ length: Math.min(24, Math.max(1, skeletonCount)) }, (_, index) => index)
  return (
    <section
      data-slot="server-facts"
      aria-label={name ? undefined : label}
      aria-labelledby={name ? nameId : undefined}
      aria-busy={loading || undefined}
      className={cn("grid min-w-0 gap-3 rounded-lg border border-border bg-surface p-3.5", className)}
      {...props}
    >
      {(name || status || action) && (
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          {name && (
            <h3 id={nameId} className="min-w-0 flex-1 truncate text-sm font-semibold" dir="auto" title={name}>
              {name}
            </h3>
          )}
          {status && <span className="flex shrink-0 items-center gap-1.5 text-xs">{status}</span>}
          {action}
        </div>
      )}
      {error ? (
        <LoadError className="py-4" description={error} onRetry={onRetry} />
      ) : loading ? (
        <div data-slot="server-facts-loading" className="grid grid-cols-2 gap-x-4 gap-y-3 sm:grid-cols-3">
          {skeletons.map((index) => (
            <div key={index} className="grid gap-1.5">
              <Skeleton className="h-3 w-16" />
              <Skeleton className="w-24" />
            </div>
          ))}
        </div>
      ) : (
        <KeyValueGrid items={facts.slice(0, Math.max(0, maxFacts))} />
      )}
    </section>
  )
}

export { ServerFacts }
