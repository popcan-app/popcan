import {
  calendarWeekdays,
  civilFromDays,
  cn,
  dayOf,
  formatTimeOf,
  monthWeeks,
  startOfWeek,
  weekdayOf,
  type CalendarEvent,
  type EventTone,
  type ZoneOffset,
} from "@popcan/ui"
import type { ReactNode } from "react"
import { t } from "../i18n"
import { dayName } from "../lib/format"

const bars: Record<EventTone, string> = {
  primary: "bg-primary",
  agent: "bg-agent",
  ok: "bg-ok",
  warn: "bg-warn",
  danger: "bg-danger",
  brand: "bg-brand",
  muted: "bg-muted-foreground",
}

const barOf = (event: CalendarEvent) => bars[event.tone ?? "primary"]

export function eventsOn(day: number, events: readonly CalendarEvent[], zone: ZoneOffset): CalendarEvent[] {
  return events
    .filter((e) => dayOf(e.start, zone) <= day && dayOf(Math.max(e.start, e.end - 1), zone) >= day)
    .toSorted((a, b) => a.start - b.start)
}

interface DaysProps {
  day: number
  today: number
  now: number
  zone: ZoneOffset
  events: readonly CalendarEvent[]
  onDay: (day: number) => void
  onOpen: (event: CalendarEvent) => void
}

function DayCell({
  day,
  chosen,
  today,
  label,
  faint,
  events,
  onPick,
}: {
  day: number
  chosen: boolean
  today: boolean
  label?: string
  faint?: boolean
  events: readonly CalendarEvent[]
  onPick: () => void
}) {
  return (
    <button
      type="button"
      aria-pressed={chosen}
      aria-current={today ? "date" : undefined}
      aria-label={t("calendar.day.label", { day: dayName(day), count: events.length })}
      onClick={onPick}
      className="group grid min-h-13 min-w-0 content-center justify-items-center gap-1 rounded-xl outline-hidden focus-visible:outline-2 focus-visible:outline-ring"
    >
      {label && <span className="text-2xs text-muted-foreground">{label}</span>}
      <span
        className={cn(
          "grid size-8.5 place-items-center rounded-full text-base font-medium tabular-nums group-hover:bg-hover group-aria-pressed:bg-foreground group-aria-pressed:text-background",
          today && !chosen && "text-primary",
          faint && !chosen && "text-muted-foreground",
        )}
      >
        {civilFromDays(day).day}
      </span>
      <span aria-hidden className="flex h-1 gap-0.5">
        {events.slice(0, 3).map((event) => (
          <span key={event.id} className={cn("size-1 rounded-full", barOf(event))} />
        ))}
      </span>
    </button>
  )
}

function Agenda({ day, today, now, zone, events, onOpen }: Omit<DaysProps, "onDay">) {
  const own = eventsOn(day, events, zone)
  const rows: ReactNode[] = own.map((event) => (
    <li key={event.id}>
      <button
        type="button"
        onClick={() => onOpen(event)}
        className={cn(
          "flex min-h-14 w-full min-w-0 items-stretch gap-3 rounded-lg py-2 text-start outline-hidden hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring",
          event.end < now && "text-muted-foreground",
        )}
      >
        <span className="grid w-12 shrink-0 content-start text-sm tabular-nums">
          {event.allDay ? (
            <span className="text-xs">{t("calendar.day.allDay")}</span>
          ) : (
            <>
              {formatTimeOf(event.start, zone)}
              <span className="text-xs text-muted-foreground">{formatTimeOf(event.end, zone)}</span>
            </>
          )}
        </span>
        <span aria-hidden className={cn("w-1 shrink-0 rounded-full", barOf(event), event.end < now && "opacity-40")} />
        <span className="grid min-w-0 flex-1 content-start gap-0.5">
          <span dir="auto" className="text-base font-medium [overflow-wrap:anywhere]">
            {event.title}
          </span>
          <span dir="auto" className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
            {[event.location, event.calendar].filter(Boolean).join(", ")}
          </span>
        </span>
      </button>
    </li>
  ))
  const at = day === today ? own.filter(({ start }) => start < now).length : -1
  const line = (
    <li
      key="now"
      aria-label={t("calendar.day.now", { time: formatTimeOf(now, zone) })}
      className="flex items-center gap-3 py-1"
    >
      <span className="w-12 shrink-0 text-xs font-medium text-primary tabular-nums">{formatTimeOf(now, zone)}</span>
      <span aria-hidden className="h-px flex-1 bg-primary" />
    </li>
  )
  return (
    <section className="min-w-0">
      <h3 className="text-title font-medium tracking-tight">
        {day === today ? t("calendar.day.today", { day: dayName(day) }) : dayName(day)}
      </h3>
      {own.length === 0 && <p className="mt-2 text-sm text-muted-foreground">{t("calendar.day.empty")}</p>}
      <ul className="mt-2 grid gap-1">{at < 0 ? rows : rows.toSpliced(at, 0, line)}</ul>
    </section>
  )
}

/** The calendar of a narrow screen: the days of a week or a month, and what is on the one that is chosen. */
export function CalendarDays({ month, day, today, events, zone, onDay, ...rest }: DaysProps & { month: boolean }) {
  const { year, month: at } = civilFromDays(day)
  const first = startOfWeek(day, 1)
  const days = month ? monthWeeks(year, at, 1).flat() : Array.from({ length: 7 }, (_, i) => first + i)
  return (
    <>
      <div role="group" aria-label={t("calendar.day.days")} className="-mx-1 border-b border-border pb-3">
        <div className="grid grid-cols-7">
          {days.map((one, index) => (
            <DayCell
              key={one}
              day={one}
              chosen={one === day}
              today={one === today}
              label={index < 7 ? calendarWeekdays[weekdayOf(one)]?.slice(0, 3) : undefined}
              faint={month && civilFromDays(one).month !== at}
              events={eventsOn(one, events, zone)}
              onPick={() => onDay(one)}
            />
          ))}
        </div>
      </div>
      <Agenda day={day} today={today} zone={zone} events={events} {...rest} />
    </>
  )
}
