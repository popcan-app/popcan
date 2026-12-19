import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { Empty } from "../empty"
import { Skeleton } from "../skeleton"
import { Tag } from "../tag"
import { ActorTag } from "../vault/actor-tag"
import { keepFirst, shortCommitHash } from "./skills-format"

export interface SkillCommit {
  hash: string
  message: string
  author: string
  authorKind?: "agent" | "person"
  timeText: string
  time?: string
  pushed?: boolean
}

export interface CommitListProps extends Omit<ComponentProps<"div">, "children" | "onSelect"> {
  label: string
  commits: readonly SkillCommit[]
  onSelect?: (hash: string) => void
  hasMore?: boolean
  onLoadMore?: () => void
  loadingMore?: boolean
  loading?: boolean
  empty?: ReactNode
  emptyTitle?: string
  maxItems?: number
  notPushedLabel?: string
  loadMoreLabel?: string
}

export interface CommitListLabels {
  emptyTitle: string
  notPushedLabel: string
  loadMoreLabel: string
}

export const commitListLabels: CommitListLabels = {
  emptyTitle: "No commits yet",
  notPushedLabel: "not pushed",
  loadMoreLabel: "Load more",
}

function CommitList({
  label,
  commits,
  onSelect,
  hasMore = false,
  onLoadMore,
  loadingMore = false,
  loading = false,
  empty,
  emptyTitle = commitListLabels.emptyTitle,
  maxItems = 500,
  notPushedLabel = commitListLabels.notPushedLabel,
  loadMoreLabel = commitListLabels.loadMoreLabel,
  className,
  ...props
}: CommitListProps) {
  const { shown } = keepFirst(commits, maxItems)
  if (loading) {
    return (
      <div data-slot="commit-list" aria-busy className={cn("grid min-w-0 gap-3", className)} {...props}>
        <Skeleton className="h-8" />
        <Skeleton className="h-8" />
        <Skeleton className="h-8" />
      </div>
    )
  }
  return (
    <div data-slot="commit-list" className={cn("grid min-w-0 gap-2", className)} {...props}>
      {shown.length === 0 ? (
        (empty ?? <Empty title={emptyTitle} />)
      ) : (
        <ol aria-label={label} className="grid min-w-0">
          {shown.map((commit, index) => {
            const last = index === shown.length - 1
            const body = (
              <span className="grid min-w-0 flex-1 text-start">
                <span dir="auto" className="truncate text-sm font-semibold" title={commit.message}>
                  {commit.message}
                </span>
                <span className="flex min-w-0 flex-wrap items-center gap-1 text-2xs text-muted-foreground">
                  <span className="font-mono">{shortCommitHash(commit.hash)}</span>
                  <span aria-hidden>·</span>
                  <ActorTag
                    actor={commit.authorKind === "agent" ? "agent" : "you"}
                    label={commit.author}
                    className="max-w-40"
                  />
                  <span aria-hidden>·</span>
                  <time dateTime={commit.time} className="tabular-nums">
                    {commit.timeText}
                  </time>
                </span>
              </span>
            )
            return (
              <li
                key={commit.hash}
                data-slot="commit-list-item"
                className="relative grid min-w-0 grid-cols-[0.875rem_minmax(0,1fr)_auto] items-start gap-2 pb-3"
              >
                {!last && <span aria-hidden className="absolute start-1.5 top-3 bottom-0 w-0.5 bg-border" />}
                <span
                  aria-hidden
                  className="relative z-10 my-1 ms-0.5 size-2.5 rounded-full border-2 border-primary bg-background"
                />
                <div className="flex min-w-0">
                  {onSelect ? (
                    <button
                      type="button"
                      className="flex min-w-0 flex-1 rounded-md outline-hidden not-disabled:hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring"
                      onClick={() => onSelect(commit.hash)}
                    >
                      {body}
                    </button>
                  ) : (
                    body
                  )}
                </div>
                {commit.pushed === false ? <Tag tone="warn">{notPushedLabel}</Tag> : <span aria-hidden />}
              </li>
            )
          })}
        </ol>
      )}
      {hasMore && onLoadMore && shown.length < maxItems && (
        <Button variant="ghost" size="sm" loading={loadingMore} className="justify-self-start" onClick={onLoadMore}>
          {loadMoreLabel}
        </Button>
      )}
    </div>
  )
}

export { CommitList }
