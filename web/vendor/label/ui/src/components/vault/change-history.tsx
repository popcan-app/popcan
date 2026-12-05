import type { ComponentProps } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { ActorTag } from "./actor-tag"
import { maskText, visibleCount, type ActorKind } from "./vault"

export type ChangeKind = "create" | "value" | "read" | "delete" | "other"

export interface ChangeHistoryItem {
  id: string
  actor: ActorKind
  actorLabel?: string
  actorDetail?: string
  time: string
  dateTime?: string
  summary: string
  kind?: ChangeKind
}

const marks: Record<ChangeKind, string> = {
  create: "bg-ok",
  value: "bg-primary",
  read: "bg-muted-foreground",
  delete: "bg-danger",
  other: "bg-muted-foreground",
}

const maxRendered = 200

export interface ChangeHistoryLabels {
  label: string
  emptyLabel: string
  showMoreLabel: (count: number) => string
  showLessLabel: string
  loadMoreLabel: string
}

export const changeHistoryLabels: ChangeHistoryLabels = {
  label: "History",
  emptyLabel: "No changes yet",
  showMoreLabel: (count) => `Show ${count} more`,
  showLessLabel: "Show less",
  loadMoreLabel: "Load older changes",
}

export interface ChangeHistoryProps extends Omit<ComponentProps<"div">, "children"> {
  items: ChangeHistoryItem[]
  label?: string
  maxItems?: number
  expanded?: boolean
  defaultExpanded?: boolean
  onExpandedChange?: (expanded: boolean) => void
  hasMore?: boolean
  onLoadMore?: () => void
  loadingMore?: boolean
  emptyLabel?: string
  showMoreLabel?: (hidden: number) => string
  showLessLabel?: string
  loadMoreLabel?: string
}

function ChangeHistory({
  items,
  label = changeHistoryLabels.label,
  maxItems = 5,
  expanded,
  defaultExpanded = false,
  onExpandedChange,
  hasMore = false,
  onLoadMore,
  loadingMore = false,
  emptyLabel = changeHistoryLabels.emptyLabel,
  showMoreLabel = changeHistoryLabels.showMoreLabel,
  showLessLabel = changeHistoryLabels.showLessLabel,
  loadMoreLabel = changeHistoryLabels.loadMoreLabel,
  className,
  ...props
}: ChangeHistoryProps) {
  const [open, setOpen] = useControllable(expanded, defaultExpanded, onExpandedChange)
  const { shown, hidden } = visibleCount(items.length, { maxItems, expanded: open, cap: maxRendered })
  const collapsible = items.length > Math.min(maxItems, maxRendered)
  const canLoad = hasMore && onLoadMore !== undefined && hidden === 0
  return (
    <div data-slot="change-history" className={cn("grid min-w-0 gap-2", className)} {...props}>
      {items.length === 0 ? (
        <p data-slot="change-history-empty" className="text-sm text-muted-foreground">
          {emptyLabel}
        </p>
      ) : (
        <ol aria-label={label} className="grid min-w-0">
          {items.slice(0, shown).map((item, index) => {
            const kind = item.kind ?? "other"
            const last = index === shown - 1
            return (
              <li
                key={item.id}
                data-slot="change-history-item"
                data-kind={kind}
                className="relative grid min-w-0 grid-cols-[--spacing(3.5)_minmax(0,1fr)] gap-2 pb-3.5"
              >
                {!last && <span aria-hidden className="absolute start-1.5 top-3.5 bottom-0 w-0.5 bg-border" />}
                <span
                  aria-hidden
                  className={cn("relative mt-0.75 size-3.5 rounded-full border-3 border-background", marks[kind])}
                />
                <div className="grid min-w-0 content-start">
                  <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                    <ActorTag actor={item.actor} label={item.actorLabel} detail={item.actorDetail} />
                    <time dateTime={item.dateTime} className="text-2xs text-muted-foreground tabular-nums">
                      {item.time}
                    </time>
                  </div>
                  <p className="mt-0.75 text-xs [overflow-wrap:anywhere]" dir="auto">
                    {item.summary}
                  </p>
                  {kind === "value" && (
                    <span aria-hidden className="mt-1 font-mono text-2xs">
                      <del className="text-danger">{maskText(6)}</del> →{" "}
                      <ins className="text-ok no-underline">{maskText(6)}</ins>
                    </span>
                  )}
                </div>
              </li>
            )
          })}
        </ol>
      )}
      {(collapsible || canLoad) && (
        <div className="flex min-w-0 flex-wrap gap-1">
          {collapsible && (
            <Button
              data-slot="change-history-toggle"
              variant="quiet"
              size="sm"
              aria-expanded={open}
              onClick={() => setOpen(!open)}
            >
              {open ? showLessLabel : showMoreLabel(hidden)}
            </Button>
          )}
          {canLoad && (
            <Button
              data-slot="change-history-load-more"
              variant="quiet"
              size="sm"
              loading={loadingMore}
              onClick={onLoadMore}
            >
              {loadMoreLabel}
            </Button>
          )}
        </div>
      )}
    </div>
  )
}

export { ChangeHistory }
