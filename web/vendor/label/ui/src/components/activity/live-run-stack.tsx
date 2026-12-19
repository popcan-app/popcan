import { ChevronDown } from "lucide-react"
import { motion } from "motion/react"
import { Children, isValidElement, useId, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { spring } from "../../motion/tokens"
import { capLeading } from "./activity-format"

export interface LiveRunStackLabels {
  moreLabel: (count: number) => string
  lessLabel: string
  overflowLabel: (count: number) => string
}

export const liveRunStackLabels: LiveRunStackLabels = {
  moreLabel: (count) => (count === 1 ? "1 more working" : `${count} more working`),
  lessLabel: "Show less",
  overflowLabel: (count) => (count === 1 ? "1 more not shown" : `${count} more not shown`),
}

const layers = [
  { y: 0, scale: 1, opacity: 1, className: "z-30" },
  {
    y: 8,
    scale: 0.94,
    opacity: 1,
    className:
      "z-20 *:bg-[color-mix(in_oklab,var(--color-surface)_82%,var(--color-sidebar))]! *:backdrop-blur-none! [&>*>*]:invisible",
  },
  {
    y: 16,
    scale: 0.88,
    opacity: 1,
    className:
      "z-10 *:bg-[color-mix(in_oklab,var(--color-surface)_64%,var(--color-sidebar))]! *:backdrop-blur-none! [&>*>*]:invisible",
  },
  { y: 16, scale: 0.88, opacity: 0, className: "z-0 [&>*>*]:invisible" },
] as const

const flat = { y: 0, scale: 1, opacity: 1 }

export interface LiveRunStackProps extends ComponentProps<"div"> {
  expanded?: boolean
  defaultExpanded?: boolean
  onExpandedChange?: (expanded: boolean) => void
  maxItems?: number
  minStacked?: number
  moreLabel?: (count: number) => string
  lessLabel?: string
  overflowLabel?: (count: number) => string
  preview?: ReactNode
}

function LiveRunStack({
  expanded,
  defaultExpanded = false,
  onExpandedChange,
  maxItems = 6,
  minStacked = 3,
  moreLabel = liveRunStackLabels.moreLabel,
  lessLabel = liveRunStackLabels.lessLabel,
  overflowLabel = liveRunStackLabels.overflowLabel,
  preview,
  className,
  children,
  ...props
}: LiveRunStackProps) {
  const listId = useId()
  const [open, setOpen] = useControllable(expanded, defaultExpanded, onExpandedChange)
  const items = Children.toArray(children)
  const { shown, hidden } = capLeading(items, maxItems, 6)
  const rest = shown.length - 1
  const stackable = items.length >= Math.max(2, Number.isFinite(minStacked) ? Math.floor(minStacked) : 3)
  const stacked = stackable && !open

  return (
    <div
      data-slot="live-run-stack"
      data-state={stacked ? "closed" : "open"}
      className={cn("grid min-w-0", className)}
      {...props}
    >
      <div
        id={listId}
        data-slot="live-run-stack-list"
        className={cn("grid min-w-0", stacked ? "mb-1.5 pb-4" : "mb-2 gap-2")}
      >
        {shown.map((item, index) => {
          const layer = layers[Math.min(index, layers.length - 1)] ?? layers[0]
          const behind = stacked && index > 0
          return (
            <motion.div
              key={isValidElement(item) && item.key !== null ? item.key : `item-${index}`}
              layout="position"
              data-slot="live-run-stack-item"
              data-behind={behind || undefined}
              inert={behind}
              aria-hidden={behind || undefined}
              initial={false}
              animate={stacked ? { y: layer.y, scale: layer.scale, opacity: layer.opacity } : flat}
              transition={spring.ui}
              className={cn("relative min-w-0 origin-bottom", stacked && "[grid-area:1/1]", stacked && layer.className)}
            >
              {item}
            </motion.div>
          )
        })}
        {!stacked && hidden > 0 && (
          <p
            data-slot="live-run-stack-overflow"
            className="min-w-0 truncate px-1.5 text-2xs text-muted-foreground tabular-nums"
          >
            {overflowLabel(hidden)}
          </p>
        )}
      </div>
      {stackable && rest > 0 && (
        <button
          type="button"
          data-slot="live-run-stack-toggle"
          aria-expanded={open}
          aria-controls={listId}
          onClick={() => setOpen(!open)}
          className="mb-1.5 flex min-h-7 w-full min-w-0 items-center gap-2 rounded-lg px-1.5 text-start text-2xs font-medium text-muted-foreground outline-hidden not-disabled:hover:bg-hover not-disabled:hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring"
        >
          {!open && preview && (
            <span
              aria-hidden
              data-slot="live-run-stack-preview"
              className="flex shrink-0 items-center *:rounded-sm *:ring-2 *:ring-sidebar *:not-first:-ms-1.5"
            >
              {preview}
            </span>
          )}
          <span className="min-w-0 flex-1 truncate tabular-nums">{open ? lessLabel : moreLabel(rest + hidden)}</span>
          <motion.span
            aria-hidden
            initial={false}
            animate={{ rotate: open ? 180 : 0 }}
            transition={spring.ui}
            className="grid shrink-0 place-items-center [&_svg]:size-3.5"
          >
            <ChevronDown />
          </motion.span>
        </button>
      )}
    </div>
  )
}

export { LiveRunStack }
