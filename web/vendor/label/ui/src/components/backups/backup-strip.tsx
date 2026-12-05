import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { backupDays, stripSummary, type BackupAttempt, type BackupDayCell, type BackupDayState } from "./strip"

const stateWords: Record<BackupDayState, string> = {
  ok: "backed up",
  failed: "failed",
  running: "running",
  missing: "no backup",
}

function defaultDayLabel(cell: BackupDayCell): string {
  const when = cell.daysAgo === 0 ? "Today" : cell.daysAgo === 1 ? "Yesterday" : `${cell.daysAgo} days ago`
  const state = cell.state === "ok" && cell.weekly ? "weekly backup" : stateWords[cell.state]
  const extra = cell.failed > 0 && cell.state !== "failed" ? `, ${cell.failed} failed` : ""
  return `${when}: ${state}${extra}`
}

function defaultSummary(label: string, cells: readonly BackupDayCell[]): string {
  const counts = stripSummary(cells)
  const parts = (["ok", "failed", "running", "missing"] as const)
    .filter((state) => counts[state] > 0)
    .map((state) => `${counts[state]} ${stateWords[state]}`)
  return parts.length > 0 ? `${label}: ${parts.join(", ")}` : label
}

const markClass: Record<BackupDayState, string> = {
  ok: "h-3 bg-ok/55",
  failed: "h-3 bg-danger/50",
  running: "h-3 bg-agent-soft inset-ring-2 inset-ring-agent motion-safe:animate-pulse",
  missing: "h-3 bg-muted",
}

const weeklyClass = "h-5 bg-ok"

const todayClass = "shadow-[0_0_0_2px_var(--color-surface),0_0_0_3px_var(--color-primary)]"

function markOf(cell: BackupDayCell) {
  return cell.state === "ok" && cell.weekly ? weeklyClass : markClass[cell.state]
}

export interface BackupStripProps extends Omit<ComponentProps<"div">, "children"> {
  label: string
  attempts: readonly BackupAttempt[]
  today: number
  days?: number
  selectedDay?: number | null
  onDayClick?: (cell: BackupDayCell) => void
  dayLabel?: (cell: BackupDayCell) => string
  disabled?: boolean
}

function BackupStrip({
  label,
  attempts,
  today,
  days = 30,
  selectedDay,
  onDayClick,
  dayLabel = defaultDayLabel,
  disabled = false,
  className,
  style,
  ...props
}: BackupStripProps) {
  const cells = backupDays(attempts, today, days)
  const selectable = selectedDay !== undefined
  const interactive = selectable || onDayClick !== undefined
  const columns = { gridTemplateColumns: `repeat(${Math.max(1, cells.length)}, minmax(0, 1fr))`, ...style }

  if (!interactive) {
    return (
      <div
        data-slot="backup-strip"
        role="img"
        aria-label={defaultSummary(label, cells)}
        className={cn("grid h-5.5 min-w-0 items-center gap-0.75", className)}
        style={columns}
        {...props}
      >
        {cells.map((cell) => (
          <span
            key={cell.day}
            data-slot="backup-strip-day"
            data-state={cell.state}
            data-weekly={cell.weekly || undefined}
            data-today={cell.daysAgo === 0 || undefined}
            title={dayLabel(cell)}
            className={cn("block min-w-0 rounded-xs", markOf(cell), cell.daysAgo === 0 && todayClass)}
          />
        ))}
      </div>
    )
  }

  return (
    <div
      data-slot="backup-strip"
      role="group"
      aria-label={label}
      className={cn("grid min-w-0 items-center gap-0.75", className)}
      style={columns}
      {...props}
    >
      {cells.map((cell) => {
        const text = dayLabel(cell)
        return (
          <button
            key={cell.day}
            type="button"
            data-slot="backup-strip-day"
            data-state={cell.state}
            data-weekly={cell.weekly || undefined}
            data-today={cell.daysAgo === 0 || undefined}
            aria-label={text}
            aria-pressed={selectable ? selectedDay === cell.day : undefined}
            title={text}
            disabled={disabled}
            onClick={onDayClick ? () => onDayClick(cell) : undefined}
            className="relative flex min-h-6 min-w-0 items-center rounded-xs outline-none not-disabled:hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring disabled:opacity-45 aria-pressed:bg-selected"
          >
            <span aria-hidden className={cn("block w-full rounded-xs", markOf(cell))} />
            {cell.daysAgo === 0 && (
              <span
                aria-hidden
                data-slot="backup-strip-today"
                className={cn(
                  "pointer-events-none absolute inset-x-0 top-1/2 h-3 -translate-y-1/2 rounded-xs",
                  todayClass,
                )}
              />
            )}
          </button>
        )
      })}
    </div>
  )
}

export type BackupLegendKey = BackupDayState | "weekly"

export interface BackupLegendProps extends Omit<ComponentProps<"ul">, "children"> {
  labels?: Partial<Record<BackupLegendKey, string>>
  items?: readonly BackupLegendKey[]
}

const legendDefaults: Record<BackupLegendKey, string> = {
  ok: "Backed up",
  weekly: "Weekly",
  failed: "Failed",
  running: "Running",
  missing: "No backup",
}

const legendMarks: Record<BackupLegendKey, string> = {
  ok: "h-2 bg-ok/55",
  weekly: "h-3 bg-ok",
  failed: "h-2 bg-danger/50",
  running: "h-2 bg-agent-soft inset-ring-1 inset-ring-agent",
  missing: "h-2 bg-muted",
}

const legendOrder: readonly BackupLegendKey[] = ["ok", "weekly", "failed", "running", "missing"]

function BackupLegend({ labels, items = legendOrder, className, ...props }: BackupLegendProps) {
  return (
    <ul
      data-slot="backup-legend"
      className={cn("flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1 text-xs text-muted-foreground", className)}
      {...props}
    >
      {items.map((key) => (
        <li key={key} data-state={key} className="flex min-w-0 items-center gap-1.5">
          <span aria-hidden className={cn("block w-2.5 shrink-0 rounded-xs", legendMarks[key])} />
          <span className="truncate">{labels?.[key] ?? legendDefaults[key]}</span>
        </li>
      ))}
    </ul>
  )
}

export { BackupLegend, BackupStrip }
