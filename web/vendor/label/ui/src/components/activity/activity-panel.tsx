import { ChevronDown } from "lucide-react"
import { motion } from "motion/react"
import { Children, useId, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Collapse } from "../../motion/collapse"
import { spring } from "../../motion/tokens"
import {
  capLeading,
  summarizeActivity,
  totalActivity,
  type ActivityCounts,
  type ActivitySummaryLabels,
} from "./activity-format"

export interface ActivityPanelProps extends Omit<ComponentProps<"section">, "title"> {
  title?: ReactNode
  counts: ActivityCounts
  summaryLabels?: Partial<ActivitySummaryLabels>
  collapsible?: boolean
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  emptyTitle?: ReactNode
  emptyDescription?: ReactNode
}

export interface ActivityPanelLabels {
  title: string
  emptyTitle: string
  summaryLabels: ActivitySummaryLabels
}

export const activityPanelLabels: ActivityPanelLabels = {
  title: "Activity",
  emptyTitle: "No activity",
  summaryLabels: {
    live: "live",
    queued: "queued",
    scheduled: "scheduled",
    separator: " · ",
  },
}

function ActivityPanel({
  title = activityPanelLabels.title,
  counts,
  summaryLabels,
  collapsible = false,
  open,
  defaultOpen = true,
  onOpenChange,
  emptyTitle = activityPanelLabels.emptyTitle,
  emptyDescription,
  className,
  children,
  ...props
}: ActivityPanelProps) {
  const titleId = useId()
  const bodyId = useId()
  const [isOpen, setOpen] = useControllable(open, defaultOpen, onOpenChange)
  const summary = summarizeActivity(counts, { ...activityPanelLabels.summaryLabels, ...summaryLabels })
  const empty = totalActivity(counts) === 0
  const shown = !collapsible || isOpen

  const titleClass = "min-w-0 truncate text-sm font-semibold"

  return (
    <section
      data-slot="activity-panel"
      data-state={shown ? "open" : "closed"}
      aria-labelledby={titleId}
      className={cn("grid min-w-0 content-start", className)}
      {...props}
    >
      <header
        data-slot="activity-panel-header"
        className="sticky top-0 z-10 -mx-2 flex min-w-0 items-center gap-2 bg-sidebar/86 pt-2 pe-2.5 pb-1.5 ps-4 backdrop-blur-sm"
      >
        <h2 id={titleId} className="flex min-w-0 shrink items-center">
          {collapsible ? (
            <button
              type="button"
              aria-expanded={isOpen}
              aria-controls={isOpen ? bodyId : undefined}
              onClick={() => setOpen(!isOpen)}
              className="-ms-1.5 flex min-h-6 max-w-full min-w-0 items-center gap-1 rounded-md px-1.5 text-start outline-hidden not-disabled:hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring"
            >
              <span className={titleClass}>{title}</span>
              <motion.span
                aria-hidden
                initial={false}
                animate={{ rotate: isOpen ? 0 : -90 }}
                transition={spring.ui}
                className="grid shrink-0 place-items-center text-muted-foreground rtl:-scale-x-100 [&_svg]:size-3.5"
              >
                <ChevronDown />
              </motion.span>
            </button>
          ) : (
            <span className={titleClass}>{title}</span>
          )}
        </h2>
        <span
          data-slot="activity-panel-summary"
          role="status"
          className="ms-auto min-w-0 shrink truncate text-2xs text-muted-foreground tabular-nums"
          title={summary || undefined}
        >
          {summary}
        </span>
      </header>
      <Collapse open={shown} id={bodyId}>
        <div data-slot="activity-panel-body" className="grid min-w-0">
          {empty && (
            <div
              data-slot="activity-panel-empty"
              className="grid min-w-0 gap-0.5 px-1.5 py-2 text-xs [overflow-wrap:anywhere]"
            >
              <p className="min-w-0 font-medium text-muted-foreground">{emptyTitle}</p>
              {emptyDescription && <p className="min-w-0 text-2xs text-muted-foreground">{emptyDescription}</p>}
            </div>
          )}
          {children}
        </div>
      </Collapse>
    </section>
  )
}

export interface ActivitySectionLabels {
  moreLabel: (count: number) => string
}

export const activitySectionLabels: ActivitySectionLabels = {
  moreLabel: (count) => `${count} more`,
}

export interface ActivitySectionProps extends Omit<ComponentProps<"div">, "title"> {
  label?: ReactNode
  maxItems?: number
  moreLabel?: (count: number) => string
  onShowAll?: () => void
}

function ActivitySection({
  label,
  maxItems = 5,
  moreLabel = activitySectionLabels.moreLabel,
  onShowAll,
  className,
  children,
  ...props
}: ActivitySectionProps) {
  const labelId = useId()
  const { shown, hidden } = capLeading(Children.toArray(children), maxItems, 5)
  if (shown.length === 0) return null
  return (
    <div data-slot="activity-section" className={cn("grid min-w-0", className)} {...props}>
      {label && (
        <p id={labelId} className="min-w-0 truncate px-1.5 pt-2.5 pb-0.75 text-2xs font-semibold text-muted-foreground">
          {label}
        </p>
      )}
      <ul aria-labelledby={label ? labelId : undefined} className="grid min-w-0">
        {shown}
      </ul>
      {hidden > 0 &&
        (onShowAll ? (
          <button
            type="button"
            data-slot="activity-section-more"
            onClick={onShowAll}
            className="flex min-h-6.5 min-w-0 items-center rounded-md px-1.5 text-start text-2xs font-medium text-muted-foreground outline-hidden not-disabled:hover:bg-hover not-disabled:hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring"
          >
            <span className="min-w-0 truncate tabular-nums">{moreLabel(hidden)}</span>
          </button>
        ) : (
          <p
            data-slot="activity-section-more"
            className="min-w-0 truncate px-1.5 text-2xs text-muted-foreground tabular-nums"
          >
            {moreLabel(hidden)}
          </p>
        ))}
    </div>
  )
}

export { ActivityPanel, ActivitySection }
