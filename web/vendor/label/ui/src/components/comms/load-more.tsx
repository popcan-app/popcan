import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"

export interface LoadMoreProps extends Omit<ComponentProps<"div">, "children"> {
  hasMore?: boolean
  onLoadMore?: () => void
  loading?: boolean
  label?: string
  summary?: string
}

function LoadMore({
  hasMore = false,
  onLoadMore,
  loading = false,
  label = "Load more",
  summary,
  className,
  ...props
}: LoadMoreProps) {
  if (!summary && !(hasMore && onLoadMore)) return null
  return (
    <div
      data-slot="load-more"
      className={cn("flex min-w-0 flex-wrap items-center justify-center gap-2 px-3 py-2", className)}
      {...props}
    >
      {summary && (
        <p aria-live="polite" className="min-w-0 text-xs text-muted-foreground tabular-nums">
          {summary}
        </p>
      )}
      {hasMore && onLoadMore && (
        <Button size="sm" variant="ghost" loading={loading} onClick={onLoadMore}>
          {label}
        </Button>
      )}
    </div>
  )
}

export { LoadMore }
