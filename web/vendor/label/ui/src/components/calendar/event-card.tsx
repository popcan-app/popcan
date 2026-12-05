import { motion } from "motion/react"
import { useId, type ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { spring } from "../../motion/tokens"
import {
  defaultEventStatusLabels,
  eventProgress,
  eventStatusText,
  formatTimeRange,
  type CalendarEventTiming,
  type CalendarClockOptions,
  type EventStatusLabels,
  type ZoneOffset,
} from "./calendar-math"
import { toneApproach, toneBar, toneFill, type EventTone } from "./calendar-tone"

export interface CalendarEvent extends CalendarEventTiming {
  title: string
  calendar?: string
  source?: string
  location?: string
  tone?: EventTone
}

export interface CalendarTimeProps extends CalendarClockOptions {
  now: number
  timeZone: ZoneOffset
}

export interface EventCardProps extends Omit<ComponentProps<"div">, "children" | "onSelect">, CalendarTimeProps {
  event: CalendarEvent
  soonMs?: number
  labels?: Partial<EventStatusLabels>
  weekdays?: readonly string[]
  onSelect?: (event: CalendarEvent) => void
}

function EventCard({
  event,
  now,
  timeZone,
  hour12,
  am,
  pm,
  soonMs,
  labels,
  weekdays,
  onSelect,
  className,
  ...props
}: EventCardProps) {
  const metaId = useId()
  const tone = event.tone ?? "primary"
  const clock = { hour12, am, pm }
  const progress = eventProgress(event.start, event.end, now, soonMs)
  const status = eventStatusText(progress, event, now, timeZone, { ...clock, labels, weekdays })
  const elapsed = { ...defaultEventStatusLabels, ...labels }.elapsed
  const origin = [event.source, event.calendar].filter(Boolean).join(" · ")
  const filled = progress.phase === "now" || progress.phase === "soon"

  return (
    <div
      data-slot="event-card"
      data-phase={progress.phase}
      data-tone={tone}
      className={cn(
        "squircle relative isolate grid min-h-13 min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-2 overflow-hidden rounded-lg bg-surface py-2 ps-3.5 pe-2.5 text-sm text-foreground shadow-raise has-focus-visible:ring-2 has-focus-visible:ring-ring",
        progress.phase === "past" && "opacity-60",
        className,
      )}
      {...props}
    >
      <span aria-hidden className={cn("absolute inset-y-2 start-1.5 w-0.75 rounded-full", toneBar[tone])} />
      {filled && (
        <motion.span
          aria-hidden
          data-slot="event-card-fill"
          initial={false}
          animate={{ scaleX: progress.ratio }}
          transition={spring.ui}
          className={cn(
            "absolute inset-0 -z-10 origin-left rtl:origin-right",
            progress.phase === "now" ? toneFill[tone] : toneApproach[tone],
            progress.phase === "soon" &&
              "[mask-image:linear-gradient(to_right,var(--color-foreground)_60%,transparent)] rtl:[mask-image:linear-gradient(to_left,var(--color-foreground)_60%,transparent)]",
          )}
        />
      )}
      <span className="grid min-w-0 gap-px">
        {onSelect ? (
          <button
            type="button"
            data-slot="event-card-title"
            dir="auto"
            title={event.title}
            aria-describedby={`${metaId} ${metaId}-status`}
            onClick={() => onSelect(event)}
            className="block min-w-0 truncate text-start font-semibold outline-none after:absolute after:inset-0 after:content-['']"
          >
            {event.title}
          </button>
        ) : (
          <span data-slot="event-card-title" dir="auto" title={event.title} className="min-w-0 truncate font-semibold">
            {event.title}
          </span>
        )}
        <span id={metaId} className="flex min-w-0 gap-2 text-xs text-muted-foreground">
          <span className="shrink-0 tabular-nums">{formatTimeRange(event.start, event.end, timeZone, clock)}</span>
          {origin && (
            <span className="min-w-0 truncate" dir="auto" title={origin}>
              {origin}
            </span>
          )}
          {event.location && (
            <span className="min-w-0 truncate" dir="auto" title={event.location}>
              {event.location}
            </span>
          )}
          {progress.phase === "now" && <span className="sr-only">{elapsed(Math.round(progress.ratio * 100))}</span>}
        </span>
      </span>
      <span
        id={`${metaId}-status`}
        data-slot="event-card-status"
        className={cn(
          "inline-flex items-center gap-1.5 text-2xs font-semibold whitespace-nowrap tabular-nums",
          progress.phase === "now" ? "text-foreground" : "text-muted-foreground",
        )}
      >
        {progress.phase === "now" && (
          <span aria-hidden className={cn("size-1.5 rounded-full motion-safe:animate-pulse", toneBar[tone])} />
        )}
        {status}
      </span>
    </div>
  )
}

export { EventCard }
