import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import {
  bucketByDay,
  civilFromDays,
  dayOf,
  calendarWeekdays,
  eventProgress,
  formatDayTitle,
  monthWeeks,
  nameAt,
  normalizeWeekStart,
  type DayNames,
} from "./calendar-math"
import { toneBar, toneSoft } from "./calendar-tone"
import type { CalendarEvent, CalendarTimeProps } from "./event-card"

export interface MonthGridLabels {
  moreLabel: (count: number) => string
}

export const monthGridLabels: MonthGridLabels = {
  moreLabel: (count) => `+${count} more`,
}

export interface MonthGridProps
  extends Omit<ComponentProps<"div">, "children">, Pick<CalendarTimeProps, "now" | "timeZone"> {
  events: readonly CalendarEvent[]
  year: number
  month: number
  weekStart?: number
  maxPerDay?: number
  fixedWeeks?: boolean
  names?: DayNames
  moreLabel?: (count: number) => string
  onEventSelect?: (event: CalendarEvent) => void
  onDaySelect?: (dayNumber: number) => void
  label?: string
}

function MonthEvent({
  event,
  now,
  onSelect,
}: {
  event: CalendarEvent
  now: number
  onSelect?: (event: CalendarEvent) => void
}) {
  const tone = event.tone ?? "primary"
  const { phase } = eventProgress(event.start, event.end, now)
  const className = cn(
    "flex min-h-4.5 w-full min-w-0 items-center gap-1.5 rounded-xs px-1 text-start text-2xs outline-hidden focus-visible:ring-2 focus-visible:ring-ring",
    onSelect && "not-disabled:hover:bg-hover",
    phase === "past" && "opacity-55",
    phase === "now" && cn("font-semibold", toneSoft[tone]),
  )
  const content = (
    <>
      <span aria-hidden className={cn("size-1.5 shrink-0 rounded-xs", toneBar[tone])} />
      <span dir="auto" className="min-w-0 truncate">
        {event.title}
      </span>
    </>
  )
  return onSelect ? (
    <button
      type="button"
      data-slot="month-grid-event"
      data-phase={phase}
      title={event.title}
      onClick={() => onSelect(event)}
      className={className}
    >
      {content}
    </button>
  ) : (
    <span data-slot="month-grid-event" data-phase={phase} title={event.title} className={className}>
      {content}
    </span>
  )
}

function MonthGrid({
  events,
  year,
  month,
  now,
  timeZone,
  weekStart = 1,
  maxPerDay = 3,
  fixedWeeks = true,
  names,
  moreLabel = monthGridLabels.moreLabel,
  onEventSelect,
  onDaySelect,
  label,
  className,
  ...props
}: MonthGridProps) {
  const weeks = Number.isFinite(year) && Number.isFinite(month) ? monthWeeks(year, month, weekStart, fixedWeeks) : []
  const first = weeks[0]?.[0] ?? 0
  const last = weeks.at(-1)?.at(-1) ?? 0
  const buckets = bucketByDay(events, first, last, timeZone)
  const today = dayOf(now, timeZone)
  const cap = Number.isFinite(maxPerDay) && maxPerDay >= 0 ? Math.trunc(maxPerDay) : 3
  const shownMonth = ((Math.trunc(month) % 12) + 12) % 12
  const weekdays = names?.weekdays ?? calendarWeekdays
  const start = normalizeWeekStart(weekStart)

  return (
    <div
      data-slot="month-grid"
      role="group"
      aria-label={label}
      className={cn("grid min-h-0 min-w-0 grid-rows-[auto_minmax(0,1fr)] text-foreground", className)}
      {...props}
    >
      <div aria-hidden data-slot="month-grid-header" className="grid grid-cols-7">
        {Array.from({ length: 7 }, (_, index) => (
          <span key={index} className="min-w-0 truncate px-1.5 py-1 text-xs text-muted-foreground">
            {nameAt(weekdays, (start + index) % 7, calendarWeekdays)}
          </span>
        ))}
      </div>
      <div
        data-slot="month-grid-body"
        className="grid auto-rows-[minmax(5.25rem,1fr)] grid-cols-7 overflow-auto border-s border-t border-border"
      >
        {weeks.flat().map((day) => {
          const date = civilFromDays(day)
          const outside = date.month !== shownMonth
          const isToday = day === today
          const dayEvents = buckets.get(day) ?? []
          const shown = dayEvents.slice(0, cap)
          const hidden = dayEvents.length - shown.length
          const title = formatDayTitle(day, names)
          const number = (
            <>
              <span className="sr-only">{title}</span>
              <span aria-hidden>{date.day}</span>
            </>
          )
          const numberClass = cn(
            "min-w-5 justify-self-start rounded-sm px-1 text-xs font-semibold tabular-nums",
            outside && "text-muted-foreground",
            isToday && "bg-primary text-primary-foreground",
          )
          return (
            <div
              key={day}
              role="group"
              aria-label={title}
              data-slot="month-grid-day"
              data-outside={outside || undefined}
              data-today={isToday || undefined}
              className={cn(
                "grid min-w-0 content-start gap-0.5 border-e border-b border-border p-1",
                outside && "bg-background",
              )}
            >
              {onDaySelect ? (
                <button
                  type="button"
                  aria-current={isToday ? "date" : undefined}
                  onClick={() => onDaySelect(day)}
                  className={cn(
                    numberClass,
                    "min-h-6 outline-hidden not-disabled:hover:bg-hover focus-visible:ring-2 focus-visible:ring-ring",
                    isToday && "not-disabled:hover:bg-primary",
                  )}
                >
                  {number}
                </button>
              ) : (
                <span aria-current={isToday ? "date" : undefined} className={numberClass}>
                  {number}
                </span>
              )}
              {shown.length > 0 && (
                <ul className="grid min-w-0 gap-px">
                  {shown.map((event) => (
                    <li key={event.id} className="min-w-0">
                      <MonthEvent event={event} now={now} onSelect={onEventSelect} />
                    </li>
                  ))}
                </ul>
              )}
              {hidden > 0 &&
                (onDaySelect ? (
                  <button
                    type="button"
                    data-slot="month-grid-more"
                    onClick={() => onDaySelect(day)}
                    className="min-h-4.5 min-w-0 justify-self-start truncate rounded-xs px-1 text-start text-2xs text-muted-foreground tabular-nums outline-hidden not-disabled:hover:bg-hover focus-visible:ring-2 focus-visible:ring-ring"
                  >
                    {moreLabel(hidden)}
                  </button>
                ) : (
                  <span
                    data-slot="month-grid-more"
                    className="min-w-0 truncate px-1 text-2xs text-muted-foreground tabular-nums"
                  >
                    {moreLabel(hidden)}
                  </span>
                ))}
            </div>
          )
        })}
      </div>
    </div>
  )
}

export { MonthGrid }
