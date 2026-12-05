import { useId, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { Field } from "../field"
import { Input } from "../input"
import { SegmentedControl, SegmentedControlItem } from "../segmented-control"
import {
  cleanWeekdays,
  convertSchedule,
  cronFields,
  defaultCronErrorText,
  defaultCronFieldLabels,
  formatTimeInput,
  MAX_CRON_LENGTH,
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
} from "./schedule"
import { taskWeekdayNames, formatRunIn, formatRunTime, runIsoTime, type RunTimeLabels } from "./task-format"

export interface ScheduleEditorLabels {
  schedule: string
  kinds: Record<ScheduleKind, string>
  every: string
  unit: string
  units: Record<IntervalUnit, string>
  time: string
  days: string
  cron: string
  cronHint: string
  nextRuns: string
  noRuns: string
  invalid: string
  inPrefix: string
}

export const defaultScheduleEditorLabels: ScheduleEditorLabels = {
  schedule: "Schedule",
  kinds: { interval: "Interval", daily: "Daily", weekly: "Weekly", cron: "Cron" },
  every: "Every",
  unit: "Unit",
  units: { minutes: "Minutes", hours: "Hours" },
  time: "Time",
  days: "Days",
  cron: "Cron expression",
  cronHint: "Minute, hour, day of month, month, day of week",
  nextRuns: "Next runs",
  noRuns: "No runs in the next four years.",
  invalid: "Fix the schedule to see the next runs.",
  inPrefix: "in",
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
  weekdayLabels = taskWeekdayNames,
  labels,
  errorText,
  cronFieldLabels,
  whenLabels,
  summary,
  className,
  ...props
}: ScheduleEditorProps) {
  const [schedule, setSchedule] = useControllable(value, defaultValue, onValueChange)
  const text = { ...defaultScheduleEditorLabels, ...labels }
  const kindsText = { ...defaultScheduleEditorLabels.kinds, ...labels?.kinds }
  const unitsText = { ...defaultScheduleEditorLabels.units, ...labels?.units }
  const messages = { ...defaultCronErrorText, ...errorText }
  const fieldNames = { ...defaultCronFieldLabels, ...cronFieldLabels }
  const errors = validateSchedule(schedule)
  const runs = errors.length === 0 ? nextRuns(schedule, now, offsetMinutes, previewCount) : []
  const daysLabelId = useId()
  const daysErrorId = useId()
  const daysInvalid = errorsFor(errors, ["days"]).length > 0
  const previewId = useId()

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
            if (isScheduleKind(kind)) setSchedule(convertSchedule(schedule, kind))
          }}
          className="max-w-full justify-self-start"
        >
          {scheduleKinds.map((kind) => (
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

        {schedule.kind === "weekly" && (
          <div data-slot="schedule-editor-days" className="grid min-w-0 gap-1.5">
            <span id={daysLabelId} className="min-w-0 text-sm font-medium [overflow-wrap:anywhere]">
              {text.days}
            </span>
            <div
              role="group"
              aria-labelledby={daysLabelId}
              aria-describedby={daysInvalid ? daysErrorId : undefined}
              className="flex min-w-0 flex-wrap gap-1"
            >
              {dayOrder.map((day) => {
                const on = cleanWeekdays(schedule.days).includes(day)
                const label = weekdayLabels[day] ?? taskWeekdayNames[day] ?? String(day)
                return (
                  <Button
                    key={day}
                    size="sm"
                    variant={on ? "primary" : "secondary"}
                    aria-pressed={on}
                    disabled={disabled}
                    onClick={() =>
                      setSchedule({
                        ...schedule,
                        days: on ? schedule.days.filter((d) => d !== day) : cleanWeekdays([...schedule.days, day]),
                      })
                    }
                    className="min-w-9"
                  >
                    {label}
                  </Button>
                )
              })}
            </div>
            <div aria-live="polite">
              {daysInvalid && (
                <p
                  id={daysErrorId}
                  data-slot="schedule-editor-error"
                  className="min-w-0 text-xs text-danger [overflow-wrap:anywhere]"
                >
                  {messages.days}
                </p>
              )}
            </div>
          </div>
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
                  {formatRunTime(at, now, offsetMinutes, whenLabels)}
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
