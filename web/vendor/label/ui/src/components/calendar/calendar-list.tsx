import { ChevronLeft, ChevronRight } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { Empty } from "../empty"
import { dayOf, formatDayTitle, groupByStartDay, pageOf, type DayNames, type EventStatusLabels } from "./calendar-math"
import { EventCard, type CalendarEvent, type CalendarTimeProps } from "./event-card"

export interface CalendarListLabels {
  today: string
  tomorrow: string
  previous: string
  next: string
  page: (page: number, pageCount: number) => string
  empty: string
  more: (count: number) => string
}

export const defaultCalendarListLabels: CalendarListLabels = {
  today: "Today",
  tomorrow: "Tomorrow",
  previous: "Earlier",
  next: "Later",
  page: (page, pageCount) => `${page} of ${pageCount}`,
  empty: "Nothing scheduled",
  more: (count) => (count === 1 ? "1 more this day" : `${count} more this day`),
}

export interface CalendarListProps extends Omit<ComponentProps<"div">, "children" | "onSelect">, CalendarTimeProps {
  events: readonly CalendarEvent[]
  page?: number
  defaultPage?: number
  onPageChange?: (page: number) => void
  pageSize?: number
  maxPerDay?: number
  grouped?: boolean
  maxItems?: number
  names?: DayNames
  labels?: Partial<CalendarListLabels>
  statusLabels?: Partial<EventStatusLabels>
  empty?: ReactNode
  onSelect?: (event: CalendarEvent) => void
}

function CalendarList({
  events,
  now,
  timeZone,
  hour12,
  am,
  pm,
  page,
  defaultPage = 0,
  onPageChange,
  pageSize = 7,
  maxPerDay = 50,
  grouped = true,
  maxItems = 50,
  names,
  labels,
  statusLabels,
  empty,
  onSelect,
  className,
  ...props
}: CalendarListProps) {
  const baseId = useId()
  const text = { ...defaultCalendarListLabels, ...labels }
  const [requested, setPage] = useControllable(page, defaultPage, onPageChange)
  const groups = groupByStartDay(events, timeZone)
  const current = pageOf(groups, requested, pageSize)
  const today = dayOf(now, timeZone)
  const perDay = Number.isFinite(maxPerDay) && maxPerDay >= 1 ? Math.trunc(maxPerDay) : 50
  const time = { now, timeZone, hour12, am, pm, labels: statusLabels, weekdays: names?.weekdays }

  if (groups.length === 0) {
    return (
      <div data-slot="calendar-list" data-state="empty" className={cn("min-w-0", className)} {...props}>
        {empty ?? <Empty title={text.empty} />}
      </div>
    )
  }

  if (!grouped) {
    const limit = Number.isFinite(maxItems) && maxItems >= 1 ? Math.trunc(maxItems) : 50
    const flat = groups.flatMap((group) => group.events).slice(0, limit)
    return (
      <div data-slot="calendar-list" data-layout="flat" className={cn("min-w-0", className)} {...props}>
        <ul className="grid min-w-0 gap-1.5">
          {flat.map((event) => (
            <li key={event.id} className="min-w-0">
              <EventCard event={event} onSelect={onSelect} {...time} />
            </li>
          ))}
        </ul>
      </div>
    )
  }

  const heading = (day: number) => {
    const title = formatDayTitle(day, names)
    if (day === today) return `${text.today} · ${title}`
    if (day === today + 1) return `${text.tomorrow} · ${title}`
    return title
  }

  return (
    <div data-slot="calendar-list" className={cn("grid min-w-0 gap-4", className)} {...props}>
      {current.items.map((group) => {
        const headingId = `${baseId}-${group.day}`
        const shown = group.events.slice(0, perDay)
        const hidden = group.events.length - shown.length
        return (
          <section
            key={group.day}
            data-slot="calendar-list-day"
            data-today={group.day === today || undefined}
            aria-labelledby={headingId}
            className="grid min-w-0 gap-1.5"
          >
            <h3
              id={headingId}
              className={cn(
                "min-w-0 truncate px-1 text-xs font-semibold",
                group.day === today ? "text-primary" : "text-muted-foreground",
              )}
            >
              {heading(group.day)}
            </h3>
            <ul className="grid min-w-0 gap-1.5">
              {shown.map((event) => (
                <li key={event.id} className="min-w-0">
                  <EventCard event={event} onSelect={onSelect} {...time} />
                </li>
              ))}
              {hidden > 0 && (
                <li data-slot="calendar-list-more" className="min-w-0 px-1 text-2xs text-muted-foreground tabular-nums">
                  {text.more(hidden)}
                </li>
              )}
            </ul>
          </section>
        )
      })}
      {current.pageCount > 1 && (
        <div data-slot="calendar-list-paging" className="flex min-w-0 flex-wrap items-center justify-between gap-2">
          <Button size="sm" variant="ghost" disabled={current.page === 0} onClick={() => setPage(current.page - 1)}>
            <ChevronLeft aria-hidden className="rtl:rotate-180" />
            <span className="truncate">{text.previous}</span>
          </Button>
          <span aria-live="polite" className="min-w-0 truncate text-xs text-muted-foreground tabular-nums">
            {text.page(current.page + 1, current.pageCount)}
          </span>
          <Button
            size="sm"
            variant="ghost"
            disabled={current.page >= current.pageCount - 1}
            onClick={() => setPage(current.page + 1)}
          >
            <span className="truncate">{text.next}</span>
            <ChevronRight aria-hidden className="rtl:rotate-180" />
          </Button>
        </div>
      )}
    </div>
  )
}

export { CalendarList }
