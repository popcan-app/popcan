import { ChevronRight, Eye } from "lucide-react"
import { motion } from "motion/react"
import { useId, useState, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Collapse } from "../../motion/collapse"
import { spring } from "../../motion/tokens"
import { Button } from "../button"
import { capLeading } from "../activity/activity-format"

export type ObservationTone = "neutral" | "agent" | "ok" | "warn" | "danger"

export interface Observation {
  id: string
  title: string
  detail?: string
  source?: string
  time?: string
  tone?: ObservationTone
  icon?: ReactNode
  diff?: ReactNode
  defaultOpen?: boolean
}

const toneClasses = {
  neutral: "bg-muted text-muted-foreground",
  agent: "bg-agent-soft text-agent",
  ok: "bg-ok-soft text-ok",
  warn: "bg-warn-soft text-warn",
  danger: "bg-danger-soft text-danger",
} as const

const defaultIcon = <Eye />

export interface ObservationListLabels {
  label: string
  loadMoreLabel: string
  showChangesLabel: string
  hideChangesLabel: string
}

export const observationListLabels: ObservationListLabels = {
  label: "Observations",
  loadMoreLabel: "Load more",
  showChangesLabel: "Show changes",
  hideChangesLabel: "Hide changes",
}

export interface ObservationListProps extends Omit<ComponentProps<"div">, "children"> {
  items: readonly Observation[]
  label?: string
  maxItems?: number
  hasMore?: boolean
  onLoadMore?: () => void
  loadingMore?: boolean
  loadMoreLabel?: string
  showChangesLabel?: string
  hideChangesLabel?: string
  empty?: ReactNode
}

interface RowProps {
  item: Observation
  showLabel: string
  hideLabel: string
}

function ObservationRow({ item, showLabel, hideLabel }: RowProps) {
  const [open, setOpen] = useState(item.defaultOpen ?? false)
  const diffId = useId()
  const tone = item.tone ?? "neutral"
  return (
    <li data-slot="observation" data-tone={tone} className="grid min-w-0 gap-1.5 py-2">
      <div className="flex min-w-0 items-start gap-2.5">
        <span
          aria-hidden
          className={cn("grid size-6 shrink-0 place-items-center rounded-md [&_svg]:size-3.5", toneClasses[tone])}
        >
          {item.icon ?? defaultIcon}
        </span>
        <div className="grid min-w-0 flex-1 gap-0.5">
          <div className="flex min-w-0 items-baseline gap-2">
            <span dir="auto" className="min-w-0 flex-1 text-sm font-medium [overflow-wrap:anywhere]">
              {item.title}
            </span>
            {item.time && (
              <span className="shrink-0 text-2xs text-muted-foreground tabular-nums" dir="auto">
                {item.time}
              </span>
            )}
          </div>
          {item.detail && (
            <p
              dir="auto"
              className="min-w-0 text-xs whitespace-pre-wrap text-muted-foreground [overflow-wrap:anywhere]"
            >
              {item.detail}
            </p>
          )}
          {(item.source || item.diff) && (
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              {item.source && (
                <span className="min-w-0 truncate text-2xs text-muted-foreground" dir="auto" title={item.source}>
                  {item.source}
                </span>
              )}
              {item.diff && (
                <Button
                  data-slot="observation-toggle"
                  size="sm"
                  variant="quiet"
                  aria-expanded={open}
                  aria-controls={diffId}
                  onClick={() => setOpen(!open)}
                  className="-ms-2"
                >
                  <span aria-hidden className="flex rtl:-scale-x-100">
                    <motion.span
                      initial={false}
                      animate={{ rotate: open ? 90 : 0 }}
                      transition={spring.ui}
                      className="flex"
                    >
                      <ChevronRight />
                    </motion.span>
                  </span>
                  <span className="truncate">{open ? hideLabel : showLabel}</span>
                </Button>
              )}
            </div>
          )}
        </div>
      </div>
      {item.diff && (
        <Collapse open={open} id={diffId}>
          <div data-slot="observation-diff" className="min-w-0 ps-8.5">
            {item.diff}
          </div>
        </Collapse>
      )}
    </li>
  )
}

function ObservationList({
  items,
  label = observationListLabels.label,
  maxItems = 100,
  hasMore = false,
  onLoadMore,
  loadingMore = false,
  loadMoreLabel = observationListLabels.loadMoreLabel,
  showChangesLabel = observationListLabels.showChangesLabel,
  hideChangesLabel = observationListLabels.hideChangesLabel,
  empty,
  className,
  ...props
}: ObservationListProps) {
  const { shown, hidden } = capLeading(items, maxItems, 100)
  return (
    <div data-slot="observation-list" className={cn("grid min-w-0", className)} {...props}>
      {shown.length === 0 ? (
        empty && <div data-slot="observation-list-empty">{empty}</div>
      ) : (
        <ul aria-label={label} className="grid min-w-0 divide-y divide-border">
          {shown.map((item) => (
            <ObservationRow key={item.id} item={item} showLabel={showChangesLabel} hideLabel={hideChangesLabel} />
          ))}
        </ul>
      )}
      {onLoadMore && (hasMore || hidden > 0) && (
        <Button
          data-slot="observation-list-more"
          size="sm"
          variant="ghost"
          loading={loadingMore}
          onClick={onLoadMore}
          className="mt-1 justify-self-start"
        >
          {loadMoreLabel}
        </Button>
      )}
    </div>
  )
}

export { ObservationList }
