import { Smartphone } from "lucide-react"
import { useId, useMemo, type ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { Dialog, DialogContent } from "../dialog"
import { KeyValueList, KeyValueRow } from "../inspector"
import {
  eventDayRange,
  formatDayTitle,
  formatTimeRange,
  formatUtcOffset,
  isAllDayLike,
  type DayNames,
  type EventStatusLabels,
} from "./calendar-math"
import { EventCard, type CalendarEvent, type CalendarTimeProps } from "./event-card"

export interface CalendarEventDetail extends CalendarEvent {
  notes?: string
  deviceId?: string
}

export interface EventDetailLabels {
  when: string
  location: string
  calendar: string
  device: string
  notes: string
  allDay: string
  openOnDevice: string
  close: string
  readOnly: string
}

export const defaultEventDetailLabels: EventDetailLabels = {
  when: "When",
  location: "Where",
  calendar: "Calendar",
  device: "Device",
  notes: "Notes",
  allDay: "All day",
  openOnDevice: "Open on device",
  close: "Close",
  readOnly: "Read from the device calendar. Edit it on the device.",
}

export const defaultMaxNotesLength = 4000

export interface EventDetailProps extends Omit<ComponentProps<"div">, "children">, CalendarTimeProps {
  event: CalendarEventDetail
  zoneLabel?: string
  names?: DayNames
  statusLabels?: Partial<EventStatusLabels>
  onOpenOnDevice?: (eventId: string, deviceId: string) => void
  openDisabledReason?: string
  opening?: boolean
  maxNotesLength?: number
  labels?: Partial<EventDetailLabels>
}

export function clipNotes(notes: string | undefined, max: number): string {
  if (!notes) return ""
  const cap = Number.isFinite(max) ? Math.max(1, Math.trunc(max)) : defaultMaxNotesLength
  const chars = Array.from(notes.trim())
  return chars.length > cap ? `${chars.slice(0, cap).join("")}…` : chars.join("")
}

export function eventWhenText(
  event: CalendarEvent,
  timeZone: CalendarTimeProps["timeZone"],
  options: { hour12?: boolean; am?: string; pm?: string; names?: DayNames; allDay: string; zoneLabel?: string },
): string {
  const range = eventDayRange(event, timeZone)
  if (!range) return ""
  const first = formatDayTitle(range.first, options.names)
  if (isAllDayLike(event)) {
    const days = range.last > range.first ? `${first} – ${formatDayTitle(range.last, options.names)}` : first
    return `${days}, ${options.allDay}`
  }
  const time = formatTimeRange(event.start, event.end, timeZone, options)
  const zone = options.zoneLabel ?? formatUtcOffset(timeZone, event.start)
  return `${first}, ${time} (${zone})`
}

function EventDetail({
  event,
  now,
  timeZone,
  hour12,
  am,
  pm,
  zoneLabel,
  names,
  statusLabels,
  onOpenOnDevice,
  openDisabledReason,
  opening = false,
  maxNotesLength = defaultMaxNotesLength,
  labels: labelOverrides,
  className,
  ...props
}: EventDetailProps) {
  const reasonId = useId()
  const notesId = useId()
  const labels = { ...defaultEventDetailLabels, ...labelOverrides }
  const when = eventWhenText(event, timeZone, { hour12, am, pm, names, allDay: labels.allDay, zoneLabel })
  const notes = clipNotes(event.notes, maxNotesLength)
  const deviceId = event.deviceId
  const canOpen = onOpenOnDevice !== undefined && deviceId !== undefined && deviceId !== ""
  const blocked = Boolean(openDisabledReason)
  return (
    <div data-slot="event-detail" className={cn("grid min-w-0 gap-3", className)} {...props}>
      <EventCard event={event} now={now} timeZone={timeZone} hour12={hour12} am={am} pm={pm} labels={statusLabels} />
      <KeyValueList data-slot="event-detail-facts">
        {when && <KeyValueRow label={labels.when} value={when} />}
        {event.location && <KeyValueRow label={labels.location} value={event.location} />}
        {event.calendar && <KeyValueRow label={labels.calendar} value={event.calendar} />}
        {event.source && <KeyValueRow label={labels.device} value={event.source} />}
      </KeyValueList>
      {notes && (
        <section data-slot="event-detail-notes" aria-labelledby={notesId} className="grid min-w-0 gap-1">
          <h3 id={notesId} className="text-2xs font-semibold text-muted-foreground">
            {labels.notes}
          </h3>
          <p dir="auto" className="min-w-0 text-sm leading-normal whitespace-pre-wrap [overflow-wrap:anywhere]">
            {notes}
          </p>
        </section>
      )}
      <p className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">{labels.readOnly}</p>
      {canOpen && (
        <div data-slot="event-detail-actions" className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1.5">
          <Button
            variant="primary"
            loading={opening}
            disabled={blocked}
            aria-describedby={blocked ? reasonId : undefined}
            onClick={() => onOpenOnDevice(event.id, deviceId)}
          >
            <Smartphone aria-hidden />
            <span className="truncate">{labels.openOnDevice}</span>
          </Button>
          {blocked && (
            <p
              id={reasonId}
              data-slot="event-detail-reason"
              dir="auto"
              className="min-w-0 flex-1 basis-40 text-xs text-muted-foreground [overflow-wrap:anywhere]"
            >
              {openDisabledReason}
            </p>
          )}
        </div>
      )}
    </div>
  )
}

export interface EventDetailDialogProps extends Omit<EventDetailProps, "event"> {
  event: CalendarEventDetail | null
  onClose: () => void
}

function EventDetailDialog({ event, onClose, labels, ...props }: EventDetailDialogProps) {
  const close = labels?.close ?? defaultEventDetailLabels.close
  const footer = useMemo(
    () => (
      <Button variant="ghost" onClick={onClose}>
        {close}
      </Button>
    ),
    [close, onClose],
  )
  return (
    <Dialog open={event !== null} onOpenChange={(open) => (open ? undefined : onClose())}>
      {event && (
        <DialogContent title={event.title} footer={footer}>
          <EventDetail event={event} labels={labels} {...props} />
        </DialogContent>
      )}
    </Dialog>
  )
}

export { EventDetail, EventDetailDialog }
