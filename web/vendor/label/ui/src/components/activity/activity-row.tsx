import { Clock } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { formatScheduleTime, isoTime } from "./activity-format"

interface RowContentProps {
  icon?: ReactNode
  label: string
  description?: string
  action?: ReactNode
}

function RowContent({ icon, label, description, action, children }: RowContentProps & { children?: ReactNode }) {
  return (
    <>
      {icon && (
        <span
          aria-hidden
          data-slot="activity-row-icon"
          className="squircle grid size-5 shrink-0 place-items-center overflow-hidden rounded-sm bg-surface-2 text-muted-foreground [&_svg]:size-3.5"
        >
          {icon}
        </span>
      )}
      <span className="min-w-0 flex-1 truncate" dir="auto" title={description ? `${label} · ${description}` : label}>
        {label}
        {description && <span className="sr-only">, {description}</span>}
      </span>
      {children}
      {action && <span className="flex shrink-0 items-center">{action}</span>}
    </>
  )
}

const rowClass = "flex min-h-6.5 min-w-0 items-center gap-2 rounded-md px-1.5 text-xs"
const metaClass = "max-w-[40%] shrink-0 truncate text-2xs text-muted-foreground tabular-nums"

export interface QueueRowProps extends Omit<ComponentProps<"li">, "children">, RowContentProps {
  position?: string
}

function QueueRow({ icon, label, description, position, action, className, ...props }: QueueRowProps) {
  return (
    <li data-slot="queue-row" className={cn(rowClass, className)} {...props}>
      <RowContent icon={icon} label={label} description={description} action={action}>
        {position && (
          <span data-slot="queue-row-position" className={metaClass} title={position}>
            {position}
          </span>
        )}
      </RowContent>
    </li>
  )
}

const clockIcon = <Clock />

export interface ScheduleRowProps extends Omit<ComponentProps<"li">, "children">, RowContentProps {
  time?: string
  at?: number
  now?: number
  timeZone?: string
  tomorrowLabel?: string
  overdueLabel?: string
}

export interface ScheduleRowLabels {
  tomorrowLabel: string
  overdueLabel: string
}

export const scheduleRowLabels: ScheduleRowLabels = {
  tomorrowLabel: "Tomorrow",
  overdueLabel: "Overdue",
}

function ScheduleRow({
  icon = clockIcon,
  label,
  description,
  action,
  time,
  at,
  now,
  timeZone,
  tomorrowLabel = scheduleRowLabels.tomorrowLabel,
  overdueLabel = scheduleRowLabels.overdueLabel,
  className,
  ...props
}: ScheduleRowProps) {
  const shown =
    time ??
    (at !== undefined && now !== undefined
      ? formatScheduleTime(at, now, { timeZone, tomorrow: tomorrowLabel, overdue: overdueLabel })
      : undefined)
  const overdue =
    time === undefined &&
    isoTime(at) !== undefined &&
    isoTime(now) !== undefined &&
    at !== undefined &&
    now !== undefined &&
    at < now
  return (
    <li data-slot="schedule-row" data-overdue={overdue || undefined} className={cn(rowClass, className)} {...props}>
      <RowContent icon={icon} label={label} description={description} action={action}>
        {shown && (
          <time
            data-slot="schedule-row-time"
            dateTime={isoTime(at)}
            title={shown}
            className={cn(metaClass, overdue && "font-medium text-warn")}
          >
            {shown}
          </time>
        )}
      </RowContent>
    </li>
  )
}

export { QueueRow, ScheduleRow }
