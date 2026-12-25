import { motion } from "motion/react"
import { useEffect, useRef, type ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { spring } from "../../motion/tokens"
import {
  bucketByDay,
  civilFromDays,
  dayOf,
  calendarWeekdays,
  eventProgress,
  formatHourMinute,
  formatDayTitle,
  formatTimeOf,
  formatTimeRange,
  hourWindow,
  isAllDayLike,
  layoutDay,
  nameAt,
  nowOffset,
  weekDays,
  weekdayOf,
  type DayLayoutItem,
  type DayNames,
} from "./calendar-math"
import { toneBar, toneEdge, toneFill, toneSoft } from "./calendar-tone"
import type { CalendarEvent, CalendarTimeProps } from "./event-card"

export interface WeekGridLabels {
  allDayLabel: string
  moreLabel: (count: number) => string
}

export const weekGridLabels: WeekGridLabels = {
  allDayLabel: "All day",
  moreLabel: (count) => `+${count} more`,
}

export interface WeekGridProps extends Omit<ComponentProps<"div">, "children">, CalendarTimeProps {
  events: readonly CalendarEvent[]
  anchor: number
  weekStart?: number
  days?: number
  startHour?: number
  endHour?: number
  hourHeight?: number
  scrollToHour?: number
  maxAllDay?: number
  names?: DayNames
  allDayLabel?: string
  moreLabel?: (count: number) => string
  onEventSelect?: (event: CalendarEvent) => void
  onDaySelect?: (dayNumber: number) => void
  label?: string
}

const columns = (count: number) => ({ gridTemplateColumns: `3.25rem repeat(${count}, minmax(0, 1fr))` })

const twoLines = 38

function WeekEvent({
  item,
  height,
  now,
  timeZone,
  clock,
  onSelect,
}: {
  item: DayLayoutItem<CalendarEvent>
  height: number
  now: number
  timeZone: CalendarTimeProps["timeZone"]
  clock: { hour12?: boolean; am?: string; pm?: string }
  onSelect?: (event: CalendarEvent) => void
}) {
  const { event } = item
  const tone = event.tone ?? "primary"
  const progress = eventProgress(event.start, event.end, now)
  const width = 100 / item.lanes
  const short = height < twoLines
  const range = formatTimeRange(event.start, event.end, timeZone, clock)
  const startTime = formatTimeOf(event.start, timeZone, clock)
  const className = cn(
    "absolute isolate min-h-4.5 overflow-hidden rounded-md ps-2 pe-1.5 text-start text-2xs text-foreground outline-hidden before:absolute before:inset-y-0 before:start-0 before:w-0.75 focus-visible:z-10 focus-visible:ring-2 focus-visible:ring-ring",
    short ? "flex items-center gap-1 leading-none" : "grid content-start py-0.75 leading-snug",
    toneSoft[tone],
    toneEdge[tone],
    progress.phase === "past" && "opacity-55",
  )
  const style = {
    top: `${item.top * 100}%`,
    height: `calc(${item.height * 100}% - 2px)`,
    insetInlineStart: `calc(${item.lane * width}% + 2px)`,
    width: `calc(${width}% - 4px)`,
  }
  const content = (
    <>
      {progress.phase === "now" && (
        <motion.span
          aria-hidden
          data-slot="week-grid-event-fill"
          initial={false}
          animate={{ scaleY: progress.ratio }}
          transition={spring.ui}
          className={cn("absolute inset-0 -z-10 origin-top", toneFill[tone])}
        />
      )}
      <span dir="auto" className={cn("min-w-0 truncate font-semibold", short && "leading-4")}>
        {event.title}
      </span>
      <span
        className={cn("min-w-0 truncate text-2xs text-muted-foreground tabular-nums", short && "shrink-[4] leading-4")}
      >
        <span aria-hidden>{startTime}</span>
        <span className="sr-only">{range}</span>
      </span>
    </>
  )
  const data = {
    "data-slot": "week-grid-event",
    "data-phase": progress.phase,
    "data-lane": item.lane,
    "data-short": short || undefined,
  }
  return onSelect ? (
    <button
      type="button"
      {...data}
      title={event.title}
      onClick={() => onSelect(event)}
      className={className}
      style={style}
    >
      {content}
    </button>
  ) : (
    <div {...data} title={event.title} className={className} style={style}>
      {content}
    </div>
  )
}

function AllDayChip({ event, onSelect }: { event: CalendarEvent; onSelect?: (event: CalendarEvent) => void }) {
  const tone = event.tone ?? "primary"
  const className = cn(
    "flex min-h-5 w-full min-w-0 items-center gap-1 rounded-sm px-1 text-start text-2xs font-medium outline-hidden focus-visible:ring-2 focus-visible:ring-ring",
    toneSoft[tone],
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
      data-slot="week-grid-all-day-event"
      title={event.title}
      onClick={() => onSelect(event)}
      className={className}
    >
      {content}
    </button>
  ) : (
    <span data-slot="week-grid-all-day-event" title={event.title} className={className}>
      {content}
    </span>
  )
}

function WeekGrid({
  events,
  anchor,
  now,
  timeZone,
  hour12,
  am,
  pm,
  weekStart = 1,
  days = 7,
  startHour = 0,
  endHour = 24,
  hourHeight = 44,
  scrollToHour,
  maxAllDay = 3,
  names,
  allDayLabel = weekGridLabels.allDayLabel,
  moreLabel = weekGridLabels.moreLabel,
  onEventSelect,
  onDaySelect,
  label,
  className,
  ...props
}: WeekGridProps) {
  const bodyRef = useRef<HTMLDivElement>(null)
  const clock = { hour12, am, pm }
  const hoursShown = hourWindow(startHour, endHour)
  const rowHeight = Number.isFinite(hourHeight) && hourHeight >= 16 ? hourHeight : 44
  const hours = hoursShown.endHour - hoursShown.startHour
  const anchorDay = dayOf(anchor, timeZone)
  const dayList = Number.isFinite(anchorDay) ? weekDays(anchorDay, weekStart, days) : []
  const today = dayOf(now, timeZone)
  const first = dayList[0] ?? 0
  const last = dayList.at(-1) ?? 0
  const buckets = bucketByDay(events, first, last, timeZone)
  const allDayCap = Number.isFinite(maxAllDay) && maxAllDay >= 1 ? Math.trunc(maxAllDay) : 3
  const hasAllDay = dayList.some((day) => (buckets.get(day) ?? []).some(isAllDayLike))
  const weekdays = names?.weekdays ?? calendarWeekdays
  const scrollTop = scrollToHour === undefined ? null : Math.max(0, (scrollToHour - hoursShown.startHour) * rowHeight)

  useEffect(() => {
    if (bodyRef.current && scrollTop !== null && Number.isFinite(scrollTop)) bodyRef.current.scrollTop = scrollTop
  }, [scrollTop])

  return (
    <div
      data-slot="week-grid"
      role="group"
      aria-label={label}
      className={cn(
        "grid min-h-0 min-w-0 text-foreground",
        hasAllDay ? "grid-rows-[auto_auto_minmax(0,1fr)]" : "grid-rows-[auto_minmax(0,1fr)]",
        className,
      )}
      {...props}
    >
      <div data-slot="week-grid-header" className="grid border-b border-border pb-1.5" style={columns(dayList.length)}>
        <span />
        {dayList.map((day) => {
          const isToday = day === today
          const content = (
            <>
              <span className="sr-only">{formatDayTitle(day, names)}</span>
              <span aria-hidden className="min-w-0 truncate text-xs text-muted-foreground">
                {nameAt(weekdays, weekdayOf(day), calendarWeekdays)}
              </span>
              <span
                aria-hidden
                className={cn(
                  "min-w-7 rounded-md px-1 text-center text-base font-semibold tabular-nums",
                  isToday && "bg-primary text-primary-foreground",
                )}
              >
                {civilFromDays(day).day}
              </span>
            </>
          )
          const shared = {
            "aria-current": isToday ? ("date" as const) : undefined,
            "data-today": isToday || undefined,
          }
          return onDaySelect ? (
            <button
              key={day}
              type="button"
              data-slot="week-grid-day-header"
              {...shared}
              onClick={() => onDaySelect(day)}
              className="grid min-w-0 justify-items-center gap-px rounded-md py-0.5 outline-hidden not-disabled:hover:bg-hover focus-visible:ring-2 focus-visible:ring-ring"
            >
              {content}
            </button>
          ) : (
            <span
              key={day}
              data-slot="week-grid-day-header"
              {...shared}
              className="grid min-w-0 justify-items-center gap-px py-0.5"
            >
              {content}
            </span>
          )
        })}
      </div>
      {hasAllDay ? (
        <div data-slot="week-grid-all-day" className="grid border-b border-border py-1" style={columns(dayList.length)}>
          <span className="min-w-0 truncate pe-2 text-end text-2xs text-muted-foreground">{allDayLabel}</span>
          {dayList.map((day) => {
            const allDay = (buckets.get(day) ?? []).filter(isAllDayLike)
            const visible = allDay.slice(0, allDayCap)
            const hidden = allDay.length - visible.length
            return (
              <ul key={day} className="grid min-w-0 content-start gap-0.5 border-s border-border px-0.5">
                {visible.map((event) => {
                  return (
                    <li key={event.id} className="min-w-0">
                      <AllDayChip event={event} onSelect={onEventSelect} />
                    </li>
                  )
                })}
                {hidden > 0 && (
                  <li className="min-w-0 truncate px-1 text-2xs text-muted-foreground tabular-nums">
                    {moreLabel(hidden)}
                  </li>
                )}
              </ul>
            )
          })}
        </div>
      ) : null}
      <div ref={bodyRef} data-slot="week-grid-body" className="min-h-0 overflow-auto">
        <div className="relative grid" style={{ ...columns(dayList.length), height: hours * rowHeight }}>
          <div aria-hidden className="grid" style={{ gridAutoRows: rowHeight }}>
            {Array.from({ length: hours }, (_, index) => (
              <span
                key={index}
                className="min-w-0 -translate-y-1.5 pe-2 text-end text-2xs text-muted-foreground tabular-nums first:translate-y-0"
              >
                {formatHourMinute(hoursShown.startHour + index, 0, clock)}
              </span>
            ))}
          </div>
          {dayList.map((day) => {
            const items = layoutDay(buckets.get(day) ?? [], day, timeZone, hoursShown)
            const line = day === today ? nowOffset(now, day, timeZone, hoursShown.startHour, hoursShown.endHour) : null
            return (
              <div
                key={day}
                role="group"
                data-slot="week-grid-day"
                data-today={day === today || undefined}
                aria-label={formatDayTitle(day, names)}
                className={cn(
                  "relative min-w-0 border-s border-border bg-[linear-gradient(var(--color-border)_1px,transparent_1px)]",
                  day === today && "bg-primary/4",
                )}
                style={{ backgroundSize: `100% ${rowHeight}px` }}
              >
                {items.map((item) => (
                  <WeekEvent
                    key={item.event.id}
                    item={item}
                    height={item.height * hours * rowHeight - 2}
                    now={now}
                    timeZone={timeZone}
                    clock={clock}
                    onSelect={onEventSelect}
                  />
                ))}
                {line !== null && (
                  <span
                    aria-hidden
                    data-slot="week-grid-now"
                    className="absolute inset-x-0 z-20 h-0.5 bg-danger before:absolute before:-start-1 before:-top-0.75 before:size-2 before:rounded-full before:bg-danger"
                    style={{ top: `${line * 100}%` }}
                  />
                )}
              </div>
            )
          })}
        </div>
      </div>
    </div>
  )
}

export { WeekGrid }
