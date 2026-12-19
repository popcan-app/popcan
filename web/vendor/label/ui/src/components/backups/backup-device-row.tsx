import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { BackupStrip } from "./backup-strip"
import type { BackupAttempt, BackupDayCell } from "./strip"

export interface BackupDeviceRowProps extends Omit<ComponentProps<"button">, "children" | "onSelect"> {
  name: string
  icon?: ReactNode
  count: string
  attempts: readonly BackupAttempt[]
  today: number
  days?: number
  stripLabel?: string
  stripName?: (name: string, days: number) => string
  dayLabel?: (cell: BackupDayCell) => string
  selected?: boolean
  onSelect?: () => void
}

export interface BackupDeviceRowLabels {
  stripName: (name: string, days: number) => string
}

export const backupDeviceRowLabels: BackupDeviceRowLabels = {
  stripName: (name, days) => `${name}, last ${days} days`,
}

function BackupDeviceRow({
  name,
  icon,
  count,
  attempts,
  today,
  days = 30,
  stripLabel,
  stripName = backupDeviceRowLabels.stripName,
  dayLabel,
  selected = false,
  onSelect,
  className,
  ...props
}: BackupDeviceRowProps) {
  return (
    <button
      type="button"
      data-slot="backup-device-row"
      aria-pressed={selected}
      onClick={onSelect}
      className={cn(
        "squircle grid w-full min-w-0 grid-cols-[minmax(8.75rem,13.75rem)_minmax(0,1fr)] items-center gap-3.5 rounded-lg bg-surface px-3 py-2.5 text-start inset-ring inset-ring-border outline-hidden",
        "not-disabled:hover:bg-hover focus-visible:ring-3 focus-visible:ring-ring/40 aria-pressed:inset-ring-2 aria-pressed:inset-ring-primary disabled:opacity-45",
        className,
      )}
      {...props}
    >
      <span
        data-slot="backup-device-row-header"
        className="grid min-w-0 grid-cols-[auto_minmax(0,1fr)] items-center gap-x-2 [&_svg]:size-4 [&_svg]:shrink-0"
      >
        {icon && (
          <span aria-hidden className="row-span-2 text-muted-foreground">
            {icon}
          </span>
        )}
        <span className={cn("min-w-0 truncate text-sm font-semibold", !icon && "col-span-2")} title={name} dir="auto">
          {name}
        </span>
        <span className={cn("min-w-0 truncate text-2xs text-muted-foreground tabular-nums", !icon && "col-span-2")}>
          {count}
        </span>
      </span>
      <BackupStrip
        label={stripLabel ?? stripName(name, days)}
        attempts={attempts}
        today={today}
        days={days}
        dayLabel={dayLabel}
      />
    </button>
  )
}

export { BackupDeviceRow }
