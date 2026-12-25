import { ChevronUp } from "lucide-react"
import { useId, type ComponentProps } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { pastEvents, type EventStatusLabels } from "./calendar-math"
import { EventCard, type CalendarEvent, type CalendarTimeProps } from "./event-card"

function cap(value: number, fallback: number): number {
  return Number.isFinite(value) && value >= 1 ? Math.trunc(value) : fallback
}

export interface PastDeckLabels {
  collapsedLabel: (count: number) => string
  hideLabel: string
  hiddenLabel: (count: number) => string
}

export const pastDeckLabels: PastDeckLabels = {
  collapsedLabel: (count) => (count === 1 ? "1 earlier today" : `${count} earlier today`),
  hideLabel: "Hide earlier",
  hiddenLabel: (count) => (count === 1 ? "1 more not shown" : `${count} more not shown`),
}

export interface PastDeckProps extends Omit<ComponentProps<"div">, "children" | "onSelect">, CalendarTimeProps {
  events: readonly CalendarEvent[]
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  onSelect?: (event: CalendarEvent) => void
  stackSize?: number
  maxItems?: number
  collapsedLabel?: (count: number) => string
  hideLabel?: string
  hiddenLabel?: (count: number) => string
  labels?: Partial<EventStatusLabels>
}

function PastDeck({
  events,
  now,
  timeZone,
  hour12,
  am,
  pm,
  open,
  defaultOpen = false,
  onOpenChange,
  onSelect,
  stackSize = 3,
  maxItems = 20,
  collapsedLabel = pastDeckLabels.collapsedLabel,
  hideLabel = pastDeckLabels.hideLabel,
  hiddenLabel = pastDeckLabels.hiddenLabel,
  labels,
  className,
  ...props
}: PastDeckProps) {
  const listId = useId()
  const [isOpen, setOpen] = useControllable(open, defaultOpen, onOpenChange)
  const past = pastEvents(events, now)
  if (past.length === 0) return null
  const time = { now, timeZone, hour12, am, pm, labels }
  const stack = past.slice(-cap(stackSize, 3))
  const limit = cap(maxItems, 20)
  const shown = past.slice(-limit)
  const hidden = past.length - shown.length

  return (
    <div
      data-slot="past-deck"
      data-state={isOpen ? "open" : "closed"}
      className={cn(
        "relative grid min-w-0 gap-1.5 rounded-lg",
        !isOpen && "pt-3.5 has-focus-visible:ring-2 has-focus-visible:ring-ring",
        className,
      )}
      {...props}
    >
      {isOpen ? (
        <ul id={listId} data-slot="past-deck-list" className="grid min-w-0 gap-1.5">
          {hidden > 0 && (
            <li className="min-w-0 px-1 text-2xs text-muted-foreground tabular-nums">{hiddenLabel(hidden)}</li>
          )}
          {shown.map((event) => (
            <li key={event.id} className="min-w-0">
              <EventCard event={event} onSelect={onSelect} {...time} />
            </li>
          ))}
        </ul>
      ) : (
        <div aria-hidden data-slot="past-deck-stack" className="grid min-w-0">
          {stack.map((event, index) => {
            const depth = stack.length - 1 - index
            return (
              <div
                key={event.id}
                data-slot="past-deck-card"
                className="min-w-0 origin-top [grid-area:1/1]"
                style={{ transform: `translateY(${-depth * 7}px) scale(${1 - depth * 0.04})` }}
              >
                <EventCard event={event} className={cn("opacity-100", depth > 0 && "shadow-none")} {...time} />
              </div>
            )
          })}
        </div>
      )}
      <button
        type="button"
        data-slot="past-deck-toggle"
        aria-expanded={isOpen}
        aria-controls={isOpen ? listId : undefined}
        onClick={() => setOpen(!isOpen)}
        className={cn(
          "inline-flex min-h-6 max-w-full min-w-0 items-center gap-1 justify-self-start rounded-sm px-1 text-start text-xs text-muted-foreground tabular-nums outline-hidden",
          isOpen
            ? "not-disabled:hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
            : "after:absolute after:inset-0 after:rounded-lg after:content-['']",
        )}
      >
        {isOpen && <ChevronUp aria-hidden className="size-3.5 shrink-0" />}
        <span className="min-w-0 truncate">{isOpen ? hideLabel : collapsedLabel(past.length)}</span>
      </button>
    </div>
  )
}

export { PastDeck }
