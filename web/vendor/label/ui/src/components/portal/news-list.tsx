import { Newspaper } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { LoadMore } from "../comms/load-more"
import { Empty } from "../empty"
import { LoadError } from "../load-error"
import { Skeleton } from "../skeleton"
import { NewsCard, type NewsCardLabels, type NewsItem } from "./news-card"

export type NewsListState = "ready" | "loading" | "error"

export interface NewsListProps extends Omit<ComponentProps<"div">, "onSelect"> {
  label: string
  items: readonly NewsItem[]
  selectedId?: string
  onOpen?: (id: string) => void
  state?: NewsListState
  error?: ReactNode
  onRetry?: () => void
  emptyTitle: ReactNode
  emptyDescription?: ReactNode
  emptyAction?: ReactNode
  hasMore?: boolean
  onLoadMore?: () => void
  loadingMore?: boolean
  loadMoreLabel?: string
  summary?: string
  totalCount?: number
  postCount?: (count: number) => string
  loadingLabel?: string
  maxItems?: number
  cardLabels?: Partial<NewsCardLabels>
  headingAs?: "h2" | "h3" | "h4"
}

export interface NewsListLabels {
  loadingLabel: string
  postCount: (count: number) => string
}

export const newsListLabels: NewsListLabels = {
  loadingLabel: "Loading",
  postCount: (count) => (count === 1 ? "1 post" : `${count} posts`),
}

const newsIcon = <Newspaper />

function NewsList({
  label,
  items,
  selectedId,
  onOpen,
  state = "ready",
  error,
  onRetry,
  emptyTitle,
  emptyDescription,
  emptyAction,
  hasMore = false,
  onLoadMore,
  loadingMore = false,
  loadMoreLabel,
  summary,
  totalCount,
  postCount = newsListLabels.postCount,
  loadingLabel = newsListLabels.loadingLabel,
  maxItems = 100,
  cardLabels,
  headingAs = "h3",
  className,
  ...props
}: NewsListProps) {
  const shown = items.slice(0, Math.max(0, Math.floor(maxItems)))
  const countText =
    summary ??
    (totalCount !== undefined && Number.isFinite(totalCount)
      ? postCount(Math.max(0, Math.floor(totalCount)))
      : undefined)
  return (
    <div
      data-slot="news-list"
      data-state={state}
      aria-busy={state === "loading" || loadingMore || undefined}
      className={cn("grid min-w-0 content-start gap-2.5", className)}
      {...props}
    >
      {state === "loading" ? (
        <div role="status" aria-label={loadingLabel} className="grid gap-2.5">
          {[0, 1, 2].map((row) => (
            <div key={row} className="grid gap-2 rounded-lg border border-border bg-surface px-3.5 py-3">
              <Skeleton className="h-3 w-1/4" />
              <Skeleton className="w-3/5" />
              <Skeleton className="h-3 w-4/5" />
            </div>
          ))}
        </div>
      ) : state === "error" ? (
        <LoadError description={error} onRetry={onRetry} />
      ) : shown.length === 0 ? (
        <Empty icon={newsIcon} title={emptyTitle} description={emptyDescription} action={emptyAction} />
      ) : (
        <>
          <ul aria-label={label} className="grid min-w-0 gap-2.5">
            {shown.map((item) => (
              <li key={item.id} className="grid min-w-0">
                <NewsCard
                  headingAs={headingAs}
                  title={item.title}
                  date={item.date}
                  dateTime={item.dateTime}
                  tag={item.tag}
                  summary={item.summary}
                  href={item.href}
                  isNew={item.isNew}
                  unread={item.unread}
                  selected={item.id === selectedId}
                  onOpen={onOpen ? () => onOpen(item.id) : undefined}
                  labels={cardLabels}
                />
              </li>
            ))}
          </ul>
          <LoadMore
            hasMore={hasMore}
            onLoadMore={onLoadMore}
            loading={loadingMore}
            label={loadMoreLabel}
            summary={countText}
          />
        </>
      )}
    </div>
  )
}

export { NewsList }
