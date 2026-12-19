import { MessageSquare } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { CountBadge } from "../count-badge"
import { Empty } from "../empty"
import { LoadError } from "../load-error"
import { Skeleton } from "../skeleton"
import { previewText } from "./comms-format"
import { ContactAvatar } from "./contact-avatar"
import { moveListFocus } from "./list-focus"
import { LoadMore } from "./load-more"

export interface SmsThreadSummary {
  id: string
  contact: string
  number?: string
  preview: string
  time: string
  dateTime?: string
  unread?: number
  line?: ReactNode
  badge?: ReactNode
}

export type SmsThreadListState = "ready" | "loading" | "error"

export interface SmsThreadListProps extends Omit<ComponentProps<"div">, "onSelect"> {
  label: string
  threads: readonly SmsThreadSummary[]
  selectedId?: string
  onSelect?: (id: string) => void
  state?: SmsThreadListState
  error?: ReactNode
  onRetry?: () => void
  emptyTitle?: ReactNode
  emptyDescription?: ReactNode
  hasMore?: boolean
  onLoadMore?: () => void
  loadingMore?: boolean
  loadMoreLabel?: string
  summary?: string
  unreadLabel?: (count: number) => string
  loadingLabel?: string
  maxItems?: number
}

const itemSelector = '[data-slot="sms-thread-list-item"]'
const smsIcon = <MessageSquare />

export interface SmsThreadListLabels {
  emptyTitle: string
  loadingLabel: string
  unreadLabel: (count: number) => string
}

export const smsThreadListLabels: SmsThreadListLabels = {
  emptyTitle: "No messages",
  loadingLabel: "Loading",
  unreadLabel: (count) => (count === 1 ? "1 unread message" : `${count} unread messages`),
}

function wholeCount(value: number, fallback: number): number {
  return Number.isFinite(value) ? Math.max(0, Math.trunc(value)) : fallback
}

function SmsThreadList({
  label,
  threads,
  selectedId,
  onSelect,
  state = "ready",
  error,
  onRetry,
  emptyTitle = smsThreadListLabels.emptyTitle,
  emptyDescription,
  hasMore = false,
  onLoadMore,
  loadingMore = false,
  loadMoreLabel,
  summary,
  unreadLabel = smsThreadListLabels.unreadLabel,
  loadingLabel = smsThreadListLabels.loadingLabel,
  maxItems = 200,
  className,
  ...props
}: SmsThreadListProps) {
  const shown = threads.slice(0, wholeCount(maxItems, 200))
  return (
    <div
      data-slot="sms-thread-list"
      data-state={state}
      aria-busy={state === "loading" || loadingMore || undefined}
      className={cn("grid min-w-0 content-start", className)}
      {...props}
    >
      {state === "loading" ? (
        <div role="status" aria-label={loadingLabel} className="grid">
          {[0, 1, 2, 3].map((row) => (
            <div key={row} className="flex items-center gap-2.5 border-b border-border px-3 py-2.5">
              <Skeleton className="size-8 shrink-0 rounded-full" />
              <div className="grid flex-1 gap-1.5">
                <Skeleton className="w-2/5" />
                <Skeleton className="h-3 w-4/5" />
              </div>
            </div>
          ))}
        </div>
      ) : state === "error" ? (
        <LoadError description={error} onRetry={onRetry} />
      ) : shown.length === 0 ? (
        <Empty icon={smsIcon} title={emptyTitle} description={emptyDescription} />
      ) : (
        <>
          <ul aria-label={label} className="grid min-w-0" onKeyDown={(event) => moveListFocus(event, itemSelector)}>
            {shown.map((thread) => {
              const contact = previewText(thread.contact, 200)
              const number = thread.number ? previewText(thread.number, 64) : ""
              const preview = previewText(thread.preview, 300)
              const unread = wholeCount(thread.unread ?? 0, 0)
              return (
                <li key={thread.id} className="min-w-0">
                  <button
                    type="button"
                    data-slot="sms-thread-list-item"
                    data-unread={unread > 0 || undefined}
                    aria-current={thread.id === selectedId ? "true" : undefined}
                    onClick={onSelect ? () => onSelect(thread.id) : undefined}
                    className="flex w-full min-w-0 items-start gap-2.5 border-b border-border px-3 py-2.5 text-start outline-hidden not-disabled:hover:bg-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring aria-[current=true]:bg-selected"
                  >
                    <ContactAvatar name={contact} seed={number || contact} />
                    <span className="grid min-w-0 flex-1 gap-px leading-snug">
                      <span className="flex min-w-0 items-baseline gap-2">
                        <span
                          dir="auto"
                          title={number && number !== contact ? `${contact} · ${number}` : contact}
                          className={cn(
                            "min-w-0 flex-1 truncate text-sm",
                            unread > 0 ? "font-semibold" : "font-medium",
                          )}
                        >
                          {contact}
                        </span>
                        <time
                          dateTime={thread.dateTime}
                          className="shrink-0 text-2xs whitespace-nowrap text-muted-foreground tabular-nums"
                        >
                          {thread.time}
                        </time>
                      </span>
                      <span className="flex min-w-0 items-center gap-2">
                        <span
                          dir="auto"
                          title={preview}
                          className={cn(
                            "min-w-0 flex-1 truncate text-xs",
                            unread > 0 ? "text-foreground" : "text-muted-foreground",
                          )}
                        >
                          {preview}
                        </span>
                        <CountBadge count={unread} label={unreadLabel(unread)} />
                      </span>
                      {(thread.line || thread.badge) && (
                        <span className="mt-1 flex min-w-0 flex-wrap items-center gap-1">
                          {thread.line}
                          {thread.badge}
                        </span>
                      )}
                    </span>
                  </button>
                </li>
              )
            })}
          </ul>
          <LoadMore
            hasMore={hasMore}
            onLoadMore={onLoadMore}
            loading={loadingMore}
            label={loadMoreLabel}
            summary={summary}
          />
        </>
      )}
    </div>
  )
}

export { SmsThreadList }
