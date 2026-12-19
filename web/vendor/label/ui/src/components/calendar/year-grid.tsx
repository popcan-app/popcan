import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import {
  bucketByDay,
  civilFromDays,
  dayOf,
  daysFromCivil,
  densityLevel,
  calendarMonths,
  calendarWeekdays,
  monthWeeks,
  nameAt,
  normalizeWeekStart,
  type CalendarEventTiming,
  type DayNames,
} from "./calendar-math"
import type { CalendarTimeProps } from "./event-card"

const density = ["", "bg-primary/14", "bg-primary/28", "bg-primary/42", "bg-primary/56"] as const

export interface YearGridLabels {
  countLabel: (count: number) => string
}

export const yearGridLabels: YearGridLabels = {
  countLabel: (count) => (count === 1 ? "1 event" : `${count} events`),
}

export interface YearGridProps
  extends Omit<ComponentProps<"div">, "children">, Pick<CalendarTimeProps, "now" | "timeZone"> {
  events: readonly CalendarEventTiming[]
  year: number
  weekStart?: number
  names?: DayNames
  countLabel?: (count: number) => string
  onMonthSelect?: (month: number) => void
  label?: string
}

function YearGrid({
  events,
  year,
  now,
  timeZone,
  weekStart = 1,
  names,
  countLabel = yearGridLabels.countLabel,
  onMonthSelect,
  label,
  className,
  ...props
}: YearGridProps) {
  const valid = Number.isFinite(year)
  const first = valid ? daysFromCivil(year, 0, 1) : 0
  const last = valid ? daysFromCivil(year + 1, 0, 1) - 1 : -1
  const buckets = bucketByDay(events, first, last, timeZone)
  const today = dayOf(now, timeZone)
  const months = names?.months ?? calendarMonths
  const weekdays = names?.weekdays ?? calendarWeekdays
  const start = normalizeWeekStart(weekStart)
  const initials = Array.from({ length: 7 }, (_, index) => {
    const weekday = (start + index) % 7
    return { weekday, text: nameAt(weekdays, weekday, calendarWeekdays).slice(0, 1) }
  })

  return (
    <div
      data-slot="year-grid"
      role="group"
      aria-label={label}
      className={cn(
        "grid min-w-0 grid-cols-[repeat(auto-fill,minmax(min(12rem,100%),1fr))] content-start gap-2.5 text-foreground",
        className,
      )}
      {...props}
    >
      {valid &&
        Array.from({ length: 12 }, (_, month) => {
          const days = monthWeeks(year, month, weekStart, true).flat()
          const count = new Set(
            days.flatMap((day) =>
              civilFromDays(day).month === month ? (buckets.get(day) ?? []).map((event) => event.id) : [],
            ),
          ).size
          const name = nameAt(months, month, calendarMonths)
          const content = (
            <>
              <span className="flex min-w-0 items-baseline justify-between gap-2">
                <span className="min-w-0 truncate text-sm font-semibold">{name}</span>
                <span className="shrink-0 text-2xs text-muted-foreground tabular-nums">{countLabel(count)}</span>
              </span>
              <span aria-hidden className="grid grid-cols-7 gap-0.5 text-center text-2xs tabular-nums">
                {initials.map((initial) => (
                  <span key={initial.weekday} className="text-muted-foreground">
                    {initial.text}
                  </span>
                ))}
                {days.map((day) => {
                  const date = civilFromDays(day)
                  if (date.month !== month) return <span key={day} />
                  const level = densityLevel(buckets.get(day)?.length ?? 0)
                  const isToday = day === today
                  return (
                    <span
                      key={day}
                      data-level={level}
                      data-today={isToday || undefined}
                      className={cn(
                        "grid aspect-square place-items-center rounded-xs text-muted-foreground",
                        density[level],
                        isToday && "bg-primary font-semibold text-primary-foreground",
                      )}
                    >
                      {date.day}
                    </span>
                  )
                })}
              </span>
            </>
          )
          const cardClass =
            "squircle grid min-w-0 content-start gap-1.5 rounded-xl border border-border bg-surface p-2.5 text-start outline-hidden focus-visible:ring-2 focus-visible:ring-ring"
          return onMonthSelect ? (
            <button
              key={month}
              type="button"
              data-slot="year-grid-month"
              aria-label={`${name} ${year}, ${countLabel(count)}`}
              onClick={() => onMonthSelect(month)}
              className={cn(cardClass, "not-disabled:hover:bg-hover")}
            >
              {content}
            </button>
          ) : (
            <div
              key={month}
              role="group"
              data-slot="year-grid-month"
              aria-label={`${name} ${year}`}
              className={cardClass}
            >
              {content}
            </div>
          )
        })}
    </div>
  )
}

export { YearGrid }
