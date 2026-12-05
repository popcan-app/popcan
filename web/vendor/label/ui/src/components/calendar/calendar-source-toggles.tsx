import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Switch } from "../switch"
import { toneBar, type EventTone } from "./calendar-tone"

export interface CalendarSource {
  id: string
  name: string
  device: string
  tone?: EventTone
  count?: number
}

export interface CalendarSourceTogglesLabels {
  title: string
  summary: (calendars: number, devices: number) => string
  events: (count: number) => string
  show: (name: string, device: string) => string
  more: (count: number) => string
}

export const defaultCalendarSourceTogglesLabels: CalendarSourceTogglesLabels = {
  title: "Calendars",
  summary: (calendars, devices) =>
    `${calendars} ${calendars === 1 ? "calendar" : "calendars"} from ${devices} ${devices === 1 ? "device" : "devices"}`,
  events: (count) => `${count} ${count === 1 ? "event" : "events"}`,
  show: (name, device) => `Show ${name} from ${device}`,
  more: (count) => `${count} more`,
}

export const defaultMaxCalendarSources = 50

export interface CalendarSourceGroup {
  device: string
  sources: CalendarSource[]
}

export function groupSourcesByDevice(sources: readonly CalendarSource[]): CalendarSourceGroup[] {
  const groups = new Map<string, CalendarSourceGroup>()
  for (const source of sources) {
    const group = groups.get(source.device) ?? { device: source.device, sources: [] }
    group.sources.push(source)
    groups.set(source.device, group)
  }
  return [...groups.values()]
}

export interface CalendarSourceTogglesProps extends Omit<
  ComponentProps<"section">,
  "children" | "onToggle" | "hidden"
> {
  sources: readonly CalendarSource[]
  hiddenIds: ReadonlySet<string> | readonly string[]
  onToggle: (sourceId: string, shown: boolean) => void
  disabled?: boolean
  disabledReason?: string
  maxItems?: number
  empty?: ReactNode
  labels?: Partial<CalendarSourceTogglesLabels>
}

function safeCount(value: number | undefined): number | undefined {
  return value === undefined || !Number.isFinite(value) ? undefined : Math.max(0, Math.trunc(value))
}

function CalendarSourceToggles({
  sources,
  hiddenIds: hiddenProp,
  onToggle,
  disabled = false,
  disabledReason,
  maxItems = defaultMaxCalendarSources,
  empty,
  labels: labelOverrides,
  className,
  ...props
}: CalendarSourceTogglesProps) {
  const titleId = useId()
  const reasonId = useId()
  const labels = { ...defaultCalendarSourceTogglesLabels, ...labelOverrides }
  const hiddenIds: ReadonlySet<string> = hiddenProp instanceof Set ? hiddenProp : new Set(hiddenProp)
  const cap = Number.isFinite(maxItems) ? Math.max(1, Math.trunc(maxItems)) : defaultMaxCalendarSources
  const shown = sources.slice(0, cap)
  const rest = sources.length - shown.length
  const groups = groupSourcesByDevice(shown)
  const deviceCount = new Set(sources.map((source) => source.device)).size
  const off = disabled || Boolean(disabledReason)
  return (
    <section
      data-slot="calendar-source-toggles"
      aria-labelledby={titleId}
      className={cn("grid min-w-0 gap-2", className)}
      {...props}
    >
      <div className="flex min-w-0 flex-wrap items-baseline gap-x-2">
        <h3 id={titleId} className="min-w-0 flex-1 truncate text-label font-semibold text-muted-foreground">
          {labels.title}
        </h3>
        {sources.length > 0 && (
          <span className="shrink-0 text-label font-medium text-muted-foreground tabular-nums">
            {labels.summary(sources.length, deviceCount)}
          </span>
        )}
      </div>
      {disabledReason && (
        <p id={reasonId} dir="auto" className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">
          {disabledReason}
        </p>
      )}
      {sources.length === 0
        ? empty
        : groups.map((group) => (
            <CalendarSourceDevice
              key={group.device}
              group={group}
              hidden={hiddenIds}
              disabled={off}
              describedBy={disabledReason ? reasonId : undefined}
              labels={labels}
              onToggle={onToggle}
            />
          ))}
      {rest > 0 && (
        <p data-slot="calendar-source-toggles-more" className="text-xs text-muted-foreground tabular-nums">
          {labels.more(rest)}
        </p>
      )}
    </section>
  )
}

interface CalendarSourceDeviceProps {
  group: CalendarSourceGroup
  hidden: ReadonlySet<string>
  disabled: boolean
  describedBy: string | undefined
  labels: CalendarSourceTogglesLabels
  onToggle: (sourceId: string, shown: boolean) => void
}

function CalendarSourceDevice({ group, hidden, disabled, describedBy, labels, onToggle }: CalendarSourceDeviceProps) {
  const deviceId = useId()
  return (
    <div data-slot="calendar-source-device" className="grid min-w-0 gap-1">
      <h4
        id={deviceId}
        dir="auto"
        title={group.device}
        className="min-w-0 truncate px-1 text-2xs font-semibold text-muted-foreground"
      >
        {group.device}
      </h4>
      <ul aria-labelledby={deviceId} className="grid min-w-0 rounded-lg border border-border bg-surface">
        {group.sources.map((source) => {
          const count = safeCount(source.count)
          const on = !hidden.has(source.id)
          return (
            <li
              key={source.id}
              data-slot="calendar-source"
              data-state={on ? "shown" : "hidden"}
              className="min-w-0 border-b border-border last:border-b-0"
            >
              <label className="flex min-h-8.5 min-w-0 items-center gap-2 px-2.5 py-1 text-sm">
                <span aria-hidden className={cn("size-2.5 shrink-0 rounded-xs", toneBar[source.tone ?? "primary"])} />
                <span dir="auto" title={source.name} className="min-w-0 flex-1 truncate">
                  {source.name}
                </span>
                {count !== undefined && (
                  <span className="shrink-0 text-xs text-muted-foreground tabular-nums">{labels.events(count)}</span>
                )}
                <Switch
                  checked={on}
                  disabled={disabled}
                  aria-label={labels.show(source.name, source.device)}
                  aria-describedby={describedBy}
                  onCheckedChange={(checked) => onToggle(source.id, checked)}
                />
              </label>
            </li>
          )
        })}
      </ul>
    </div>
  )
}

export { CalendarSourceToggles }
