import { TriangleAlert } from "lucide-react"
import { useMemo, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Callout } from "../callout"
import { Dialog, DialogContent } from "../dialog"
import { Meter } from "../meter"
import { StatusDot, type Status } from "../status-dot"
import { CleanupNotice, StorageCleanup, type CleanupItem, type CleanupStatus } from "../storage-cleanup"
import { Tag } from "../tag"
import { WidgetCard, WidgetStat } from "../widgets/widget-card"
import { WidgetChart } from "../widgets/widget-chart"

const warningIcon = <TriangleAlert />

export interface ServerUsage {
  used: number
  total: number
}

export interface ServerPill {
  id: string
  icon: ReactNode
  label: string
  value: ReactNode
}

export interface ServerCardLabels {
  cpuUnit: string
  memoryLabel: string
  diskLabel: string
  uptimeLabel: (uptime: string) => string
  cpuChartLabel: (name: string) => string
  memoryMeterLabel: (name: string) => string
  diskMeterLabel: (name: string) => string
  cleanupTitle: (name: string) => string
  statusLabels: Record<Status, string>
}

export const serverCardLabels: ServerCardLabels = {
  cpuUnit: "CPU",
  memoryLabel: "Memory",
  diskLabel: "Disk",
  uptimeLabel: (uptime) => `up ${uptime}`,
  cpuChartLabel: (name) => `CPU load on ${name}`,
  memoryMeterLabel: (name) => `Memory on ${name}`,
  diskMeterLabel: (name) => `Disk on ${name}`,
  cleanupTitle: (name) => `Clean up ${name}`,
  statusLabels: { ok: "Online", busy: "Busy", warn: "Needs attention", error: "Unreachable", off: "Offline" },
}

export const defaultDiskWarn = 0.75

export function formatGigabytes(value: number): string {
  const safe = Number.isFinite(value) && value > 0 ? value : 0
  return `${Number.isInteger(safe) ? safe : safe.toFixed(1)} GB`
}

export interface ServerCardProps extends Omit<ComponentProps<"article">, "title"> {
  name: string
  role?: string
  uptime?: string
  status?: Status
  cpu: readonly number[]
  cpuNow: number
  temperature?: string
  memory: ServerUsage
  disk: ServerUsage
  formatSize?: (value: number) => string
  pills?: readonly ServerPill[]
  warning?: string
  onWarningClick?: () => void
  cleanupItems?: readonly CleanupItem[]
  onCleanUp?: (selectedIds: string[]) => void
  cleanupStatus?: CleanupStatus
  cleanupFreedBytes?: number
  cleanupError?: string
  cleanupOpen?: boolean
  defaultCleanupOpen?: boolean
  onCleanupOpenChange?: (open: boolean) => void
  cpuUnit?: string
  memoryLabel?: string
  diskLabel?: string
  uptimeLabel?: (uptime: string) => string
  cpuChartLabel?: (name: string) => string
  memoryMeterLabel?: (name: string) => string
  diskMeterLabel?: (name: string) => string
  cleanupTitle?: (name: string) => string
  statusLabels?: Partial<Record<Status, string>>
}

const noPills: readonly ServerPill[] = []

function percentOf(value: number): string {
  return `${Math.round(Number.isFinite(value) ? Math.min(100, Math.max(0, value)) : 0)}%`
}

function UsageMeter({
  label,
  meterLabel,
  usage,
  format,
  tone,
  warnAt,
}: {
  label: string
  meterLabel: string
  usage: ServerUsage
  format: (value: number) => string
  tone?: "agent"
  warnAt?: number
}) {
  const used = format(usage.used)
  const total = format(usage.total)
  return (
    <div
      data-slot="server-card-usage"
      className="grid min-w-0 grid-cols-[auto_minmax(0,1fr)] items-baseline gap-x-1.5 gap-y-1 text-2xs"
    >
      <span className="text-muted-foreground">{label}</span>
      <span className="justify-self-end truncate text-xs font-semibold tabular-nums" title={`${used} / ${total}`}>
        {used}
        <span className="text-2xs font-normal text-muted-foreground"> / {total}</span>
      </span>
      <Meter
        value={usage.used}
        max={usage.total}
        label={meterLabel}
        valueText={`${used} / ${total}`}
        tone={tone}
        thresholds={warnAt === undefined ? undefined : { warn: warnAt }}
        className="col-span-2"
      />
    </div>
  )
}

function ServerCard({
  name,
  role,
  uptime,
  status = "ok",
  cpu,
  cpuNow,
  temperature,
  memory,
  disk,
  formatSize = formatGigabytes,
  pills = noPills,
  warning,
  onWarningClick,
  cleanupItems,
  onCleanUp,
  cleanupStatus,
  cleanupFreedBytes,
  cleanupError,
  cleanupOpen,
  defaultCleanupOpen = false,
  onCleanupOpenChange,
  cpuUnit = serverCardLabels.cpuUnit,
  memoryLabel = serverCardLabels.memoryLabel,
  diskLabel = serverCardLabels.diskLabel,
  uptimeLabel = serverCardLabels.uptimeLabel,
  cpuChartLabel = serverCardLabels.cpuChartLabel,
  memoryMeterLabel = serverCardLabels.memoryMeterLabel,
  diskMeterLabel = serverCardLabels.diskMeterLabel,
  cleanupTitle = serverCardLabels.cleanupTitle,
  statusLabels,
  className,
  ...props
}: ServerCardProps) {
  const [open, setOpen] = useControllable(cleanupOpen, defaultCleanupOpen, onCleanupOpenChange)
  const canClean = Boolean(warning && cleanupItems && onCleanUp)
  const statusText = statusLabels?.[status] ?? serverCardLabels.statusLabels[status]
  const icon = useMemo(() => <StatusDot status={status} label={statusText} />, [status, statusText])
  const aside = useMemo(() => (role ? <Tag>{role}</Tag> : undefined), [role])
  const badge = useMemo(
    () =>
      uptime ? (
        <span data-slot="server-card-uptime" className="pe-1.5 pt-1.5 text-2xs text-muted-foreground tabular-nums">
          {uptimeLabel(uptime)}
        </span>
      ) : undefined,
    [uptime, uptimeLabel],
  )
  return (
    <WidgetCard
      data-slot="server-card"
      data-status={status}
      title={name}
      icon={icon}
      mono
      aside={aside}
      badge={badge}
      className={cn("gap-1.5 pb-3", className)}
      {...props}
    >
      <div className="flex min-w-0 items-baseline justify-between gap-2">
        <WidgetStat value={percentOf(cpuNow)} unit={cpuUnit} />
        {temperature && (
          <span className="shrink-0 text-xs text-muted-foreground tabular-nums" dir="auto">
            {temperature}
          </span>
        )}
      </div>
      <WidgetChart values={cpu} label={cpuChartLabel(name)} className="-mx-3.5 h-11 min-h-0 flex-none" />
      <div className="mt-1 grid min-w-0 grid-cols-2 gap-3">
        <UsageMeter
          label={memoryLabel}
          meterLabel={memoryMeterLabel(name)}
          usage={memory}
          format={formatSize}
          tone="agent"
        />
        <UsageMeter
          label={diskLabel}
          meterLabel={diskMeterLabel(name)}
          usage={disk}
          format={formatSize}
          warnAt={defaultDiskWarn}
        />
      </div>
      {pills.length > 0 && (
        <ul
          data-slot="server-card-pills"
          className="mt-1 flex min-w-0 flex-wrap gap-1.5 text-label text-muted-foreground tabular-nums [&_svg]:size-3.5 [&_svg]:shrink-0"
        >
          {pills.map((pill) => (
            <li
              key={pill.id}
              title={pill.label}
              className="flex min-h-6 max-w-full min-w-0 items-center gap-1 rounded-full bg-surface-2 px-2"
            >
              <span aria-hidden className="contents">
                {pill.icon}
              </span>
              <span className="sr-only">{pill.label}: </span>
              <span className="min-w-0 truncate">{pill.value}</span>
            </li>
          ))}
        </ul>
      )}
      {warning && !canClean && !onWarningClick && (
        <Callout tone="warn" icon={warningIcon} className="mt-1">
          {warning}
        </Callout>
      )}
      {warning && (canClean || onWarningClick) && (
        <CleanupNotice
          className="mt-1"
          message={warning}
          onClick={() => {
            onWarningClick?.()
            if (canClean) setOpen(true)
          }}
        />
      )}
      {canClean && cleanupItems && onCleanUp && (
        <Dialog open={open} onOpenChange={setOpen}>
          <DialogContent title={cleanupTitle(name)} showClose>
            <StorageCleanup
              items={cleanupItems}
              framed={false}
              status={cleanupStatus}
              freedBytes={cleanupFreedBytes}
              error={cleanupError}
              onCleanUp={onCleanUp}
            />
          </DialogContent>
        </Dialog>
      )}
    </WidgetCard>
  )
}

export { ServerCard }
