import { useId, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { Checkbox } from "../checkbox"
import { Field } from "../field"
import { Input } from "../input"
import { SegmentedControl, SegmentedControlItem } from "../segmented-control"
import { Select, SelectContent, SelectItem, SelectTrigger } from "../select"
import {
  cleanWeekdays,
  convertSchedule,
  defaultScheduleWindow,
  cronFields,
  formatTimeInput,
  MAX_CRON_LENGTH,
  MAX_CRON_PARTS,
  MAX_SCHEDULE_INTERVAL,
  MAX_NEXT_RUNS,
  nextRuns,
  parseTimeInput,
  scheduleKinds,
  validateSchedule,
  type CronErrorCode,
  type CronField,
  type IntervalUnit,
  type Schedule,
  type ScheduleError,
  type ScheduleErrorCode,
  type ScheduleKind,
  type ScheduleWindow,
} from "./schedule"
import { formatRunIn, formatRunTime, runIsoTime, type RunTimeLabels } from "./task-format"

export interface ScheduleEditorLabels {
  schedule: string
  kinds: Record<ScheduleKind, string>
  every: string
  unit: string
  units: Record<IntervalUnit, string>
  time: string
  days: string
  window: string
  windowFrom: string
  windowTo: string
  windowDays: string
  event: string
  eventPlaceholder: string
  eventRuns: string
  cron: string
  cronHint: string
  nextRuns: string
  noRuns: string
  invalid: string
  inPrefix: string
  weekdayLabels: readonly string[]
  errorText: Record<CronErrorCode | ScheduleErrorCode, string>
  cronFieldLabels: Record<CronField, string>
  whenLabels: RunTimeLabels
}

export const scheduleEditorLabels: ScheduleEditorLabels = {
  schedule: "Schedule",
  kinds: { interval: "Interval", daily: "Daily", weekly: "Weekly", cron: "Cron", event: "On event" },
  every: "Every",
  unit: "Unit",
  units: { minutes: "Minutes", hours: "Hours" },
  time: "Time",
  days: "Days",
  window: "Only between",
  windowFrom: "From",
  windowTo: "To",
  windowDays: "On days",
  event: "Event",
  eventPlaceholder: "Choose an event",
  eventRuns: "Runs each time the event happens.",
  cron: "Cron expression",
  cronHint: "Minute, hour, day of month, month, day of week",
  nextRuns: "Next runs",
  noRuns: "No runs in the next four years.",
  invalid: "Fix the schedule to see the next runs.",
  inPrefix: "in",
  weekdayLabels: ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"],
  errorText: {
    empty: "Enter five fields: minute, hour, day of month, month and day of week.",
    tooLong: `Use at most ${MAX_CRON_LENGTH} characters.`,
    fieldCount: "Use exactly five fields: minute, hour, day of month, month and day of week.",
    syntax: "Use numbers, *, ranges like 1-5, lists like 1,3 and steps like */15.",
    range: "A value is out of range for this field.",
    step: "A step must be at least 1 and fit the field.",
    tooMany: `Use at most ${MAX_CRON_PARTS} list items in one field.`,
    interval: "Choose a whole number in the allowed range.",
    time: "Choose a time.",
    days: "Choose at least one day.",
    window: "The window must start before it ends.",
    event: "Choose an event from the list.",
  },
  cronFieldLabels: {
    minute: "Minute",
    hour: "Hour",
    dayOfMonth: "Day of month",
    month: "Month",
    dayOfWeek: "Day of week",
  },
  whenLabels: {
    today: "Today",
    tomorrow: "Tomorrow",
    yesterday: "Yesterday",
    weekdays: ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"],
    months: ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"],
  },
}

export interface ScheduleEvent {
  id: string
  label: string
}

export interface ScheduleEditorProps extends Omit<ComponentProps<"div">, "defaultValue" | "onChange"> {
  value?: Schedule
  defaultValue?: Schedule
  onValueChange?: (schedule: Schedule) => void
  now: number
  offsetMinutes?: number
  timeZoneLabel?: string
  disabled?: boolean
  previewCount?: number
  firstDayOfWeek?: 0 | 1
  events?: readonly ScheduleEvent[]
  weekdayLabels?: readonly string[]
  labels?: Partial<ScheduleEditorLabels>
  errorText?: Partial<Record<CronErrorCode | ScheduleErrorCode, string>>
  cronFieldLabels?: Partial<Record<CronField, string>>
  whenLabels?: Partial<RunTimeLabels>
  summary?: ReactNode
}

const fallbackSchedule: Schedule = { kind: "daily", at: 9 * 60 }

function isScheduleKind(value: string): value is ScheduleKind {
  return (scheduleKinds as readonly string[]).includes(value)
}

function isCronField(value: string): value is CronField {
  return (cronFields as readonly string[]).includes(value)
}

function isUnit(value: string): value is IntervalUnit {
  return value === "minutes" || value === "hours"
}

const noEvents: readonly ScheduleEvent[] = []

interface DayPickerProps {
  label: string
  days: readonly number[]
  order: readonly number[]
  names: readonly string[]
  error?: string
  disabled: boolean
  onChange: (days: number[]) => void
}

function DayPicker({ label, days, order, names, error, disabled, onChange }: DayPickerProps) {
  const labelId = useId()
  const errorId = useId()
  const picked = cleanWeekdays(days)
  return (
    <div data-slot="schedule-editor-days" className="grid min-w-0 gap-1.5">
      <span id={labelId} className="min-w-0 text-sm font-medium [overflow-wrap:anywhere]">
        {label}
      </span>
      <div
        role="group"
        aria-labelledby={labelId}
        aria-describedby={error ? errorId : undefined}
        className="flex min-w-0 flex-wrap gap-1"
      >
        {order.map((day) => {
          const on = picked.includes(day)
          return (
            <Button
              key={day}
              size="sm"
              variant={on ? "primary" : "secondary"}
              aria-pressed={on}
              disabled={disabled}
              onClick={() => onChange(on ? picked.filter((d) => d !== day) : cleanWeekdays([...picked, day]))}
              className="min-w-9"
            >
              {names[day] ?? String(day)}
            </Button>
          )
        })}
      </div>
      <div aria-live="polite">
        {error && (
          <p
            id={errorId}
            data-slot="schedule-editor-error"
            className="min-w-0 text-xs text-danger [overflow-wrap:anywhere]"
          >
            {error}
          </p>
        )}
      </div>
    </div>
  )
}

function errorsFor(errors: readonly ScheduleError[], fields: readonly ScheduleError["field"][]): ScheduleError[] {
  return errors.filter((error) => fields.includes(error.field))
}

function ScheduleEditor({
  value,
  defaultValue = fallbackSchedule,
  onValueChange,
  now,
  offsetMinutes = 0,
  timeZoneLabel,
  disabled = false,
  previewCount = MAX_NEXT_RUNS,
  firstDayOfWeek = 1,
  events = noEvents,
  weekdayLabels: weekdayLabelsProp,
  labels,
  errorText,
  cronFieldLabels,
  whenLabels,
  summary,
  className,
  ...props
}: ScheduleEditorProps) {
  const [schedule, setSchedule] = useControllable(value, defaultValue, onValueChange)
  const text = { ...scheduleEditorLabels, ...labels }
  const kindsText = { ...scheduleEditorLabels.kinds, ...labels?.kinds }
  const unitsText = { ...scheduleEditorLabels.units, ...labels?.units }
  const messages = { ...scheduleEditorLabels.errorText, ...labels?.errorText, ...errorText }
  const fieldNames = { ...scheduleEditorLabels.cronFieldLabels, ...labels?.cronFieldLabels, ...cronFieldLabels }
  const when = { ...scheduleEditorLabels.whenLabels, ...labels?.whenLabels, ...whenLabels }
  const weekdayLabels = weekdayLabelsProp ?? text.weekdayLabels
  const eventIds = events.map((event) => event.id)
  const errors = validateSchedule(schedule, schedule.kind === "event" ? eventIds : undefined)
  const runs = errors.length === 0 ? nextRuns(schedule, now, offsetMinutes, previewCount) : []
  const kinds = scheduleKinds.filter((kind) => kind !== "event" || events.length > 0 || schedule.kind === "event")
  const previewId = useId()
  const setWindow = (window: ScheduleWindow | undefined) => {
    if (schedule.kind === "interval") setSchedule({ ...schedule, window })
  }

  const describe = (list: readonly ScheduleError[]) =>
    list.length === 0
      ? undefined
      : list.map((error) => {
          const message = messages[error.code]
          const prefix = isCronField(error.field) ? `${fieldNames[error.field]}: ` : ""
          return (
            <span key={`${error.field}-${error.code}`} className="block">
              {prefix}
              {message}
            </span>
          )
        })

  const dayOrder = Array.from({ length: 7 }, (_, index) => (index + firstDayOfWeek) % 7)

  return (
    <div data-slot="schedule-editor" className={cn("grid min-w-0 gap-3.5", className)} {...props}>
      <div
        data-slot="schedule-editor-controls"
        className="grid min-w-0 gap-2 rounded-lg border border-border bg-surface p-2.5"
      >
        <SegmentedControl
          aria-label={text.schedule}
          value={schedule.kind}
          disabled={disabled}
          onValueChange={(kind) => {
            if (isScheduleKind(kind)) setSchedule(convertSchedule(schedule, kind, events[0]?.id))
          }}
          className="max-w-full justify-self-start"
        >
          {kinds.map((kind) => (
            <SegmentedControlItem key={kind} value={kind}>
              <span className="truncate">{kindsText[kind]}</span>
            </SegmentedControlItem>
          ))}
        </SegmentedControl>

        {schedule.kind === "interval" && (
          <Field label={text.every} error={describe(errorsFor(errors, ["every"]))} disabled={disabled}>
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              <Input
                type="number"
                inputMode="numeric"
                min={1}
                max={MAX_SCHEDULE_INTERVAL[schedule.unit]}
                step={1}
                value={Number.isFinite(schedule.every) ? String(schedule.every) : ""}
                onChange={(event) => setSchedule({ ...schedule, every: event.target.valueAsNumber })}
                className="w-24 tabular-nums"
              />
              <SegmentedControl
                aria-label={text.unit}
                value={schedule.unit}
                disabled={disabled}
                onValueChange={(unit) => {
                  if (isUnit(unit)) setSchedule({ ...schedule, unit })
                }}
              >
                <SegmentedControlItem value="minutes">{unitsText.minutes}</SegmentedControlItem>
                <SegmentedControlItem value="hours">{unitsText.hours}</SegmentedControlItem>
              </SegmentedControl>
            </div>
          </Field>
        )}

        {schedule.kind === "interval" && (
          <Field label={text.window} layout="choice" disabled={disabled}>
            <Checkbox
              checked={schedule.window !== undefined}
              onCheckedChange={(checked) => setWindow(checked === true ? defaultScheduleWindow : undefined)}
            />
          </Field>
        )}

        {schedule.kind === "interval" && schedule.window && (
          <div data-slot="schedule-editor-window" className="grid min-w-0 gap-2">
            <div className="flex min-w-0 flex-wrap items-start gap-2">
              <Field label={text.windowFrom} disabled={disabled}>
                <Input
                  type="time"
                  step={60}
                  value={formatTimeInput(schedule.window.from)}
                  aria-invalid={errorsFor(errors, ["window"]).length > 0 || undefined}
                  onChange={(event) =>
                    schedule.window && setWindow({ ...schedule.window, from: parseTimeInput(event.target.value) })
                  }
                  className="w-32 tabular-nums"
                />
              </Field>
              <Field label={text.windowTo} error={describe(errorsFor(errors, ["window"]))} disabled={disabled}>
                <Input
                  type="time"
                  step={60}
                  value={formatTimeInput(schedule.window.to)}
                  onChange={(event) =>
                    schedule.window && setWindow({ ...schedule.window, to: parseTimeInput(event.target.value) })
                  }
                  className="w-32 tabular-nums"
                />
              </Field>
            </div>
            <DayPicker
              label={text.windowDays}
              days={schedule.window.days}
              order={dayOrder}
              names={weekdayLabels}
              error={errorsFor(errors, ["windowDays"]).length > 0 ? messages.days : undefined}
              disabled={disabled}
              onChange={(days) => schedule.window && setWindow({ ...schedule.window, days })}
            />
          </div>
        )}

        {schedule.kind === "weekly" && (
          <DayPicker
            label={text.days}
            days={schedule.days}
            order={dayOrder}
            names={weekdayLabels}
            error={errorsFor(errors, ["days"]).length > 0 ? messages.days : undefined}
            disabled={disabled}
            onChange={(days) => setSchedule({ ...schedule, days })}
          />
        )}

        {(schedule.kind === "daily" || schedule.kind === "weekly") && (
          <Field label={text.time} error={describe(errorsFor(errors, ["at"]))} disabled={disabled}>
            <Input
              type="time"
              step={60}
              value={formatTimeInput(schedule.at)}
              onChange={(event) => setSchedule({ ...schedule, at: parseTimeInput(event.target.value) })}
              className="w-32 tabular-nums"
            />
          </Field>
        )}

        {schedule.kind === "cron" && (
          <Field label={text.cron} description={text.cronHint} error={describe(errors)} disabled={disabled}>
            <Input
              value={schedule.expression}
              maxLength={MAX_CRON_LENGTH}
              spellCheck={false}
              autoComplete="off"
              autoCapitalize="off"
              dir="ltr"
              onChange={(event) => setSchedule({ ...schedule, expression: event.target.value })}
              className="font-mono"
            />
          </Field>
        )}

        {schedule.kind === "event" && (
          <Field label={text.event} error={describe(errorsFor(errors, ["event"]))} disabled={disabled}>
            <Select
              value={eventIds.includes(schedule.event) ? schedule.event : ""}
              onValueChange={(event) => setSchedule({ ...schedule, event })}
            >
              <SelectTrigger placeholder={text.eventPlaceholder} className="max-w-full" />
              <SelectContent>
                {events.map((event) => (
                  <SelectItem key={event.id} value={event.id}>
                    {event.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
        )}

        {summary && (
          <p
            data-slot="schedule-editor-summary"
            className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]"
            dir="auto"
          >
            {summary}
          </p>
        )}
      </div>

      <section data-slot="schedule-editor-preview" aria-labelledby={previewId} className="grid min-w-0 gap-1.5">
        <h3
          id={previewId}
          className="mx-1 min-w-0 text-2xs font-semibold text-muted-foreground [overflow-wrap:anywhere]"
        >
          {text.nextRuns}
          {timeZoneLabel && <span className="font-normal"> · {timeZoneLabel}</span>}
        </h3>
        {errors.length > 0 ? (
          <p className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">{text.invalid}</p>
        ) : schedule.kind === "event" ? (
          <p className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">{text.eventRuns}</p>
        ) : runs.length === 0 ? (
          <p className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">{text.noRuns}</p>
        ) : (
          <ol className="grid min-w-0 divide-y divide-border rounded-lg border border-border bg-surface">
            {runs.map((at, index) => (
              <li
                key={at}
                className="flex min-h-8.5 min-w-0 flex-wrap items-center justify-between gap-x-2.5 px-2.5 py-1"
              >
                <time dateTime={runIsoTime(at)} className="min-w-0 truncate text-sm tabular-nums">
                  {formatRunTime(at, now, offsetMinutes, when)}
                </time>
                {index === 0 && (
                  <span className="min-w-0 truncate text-sm text-muted-foreground tabular-nums">
                    {formatRunIn(at - now, text.inPrefix)}
                  </span>
                )}
              </li>
            ))}
          </ol>
        )}
      </section>
    </div>
  )
}

export { ScheduleEditor }
