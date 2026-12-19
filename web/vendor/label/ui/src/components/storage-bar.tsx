import type { ComponentProps } from "react"
import { cn } from "../lib/utils"
import { formatBytes } from "./data-display/files"
import { Skeleton } from "./skeleton"

const tones = {
  "chart-1": "bg-chart-1",
  "chart-2": "bg-chart-2",
  "chart-3": "bg-chart-3",
  "chart-4": "bg-chart-4",
  "chart-5": "bg-chart-5",
  muted: "bg-muted-foreground",
} as const

export type StorageTone = keyof typeof tones

const cycle: StorageTone[] = ["chart-1", "chart-2", "chart-3", "chart-4", "chart-5"]

export interface StorageSegment {
  id: string
  label: string
  bytes: number
  detail?: string
  tone?: StorageTone
}

export interface StorageBarLabels {
  freeLabel: string
  emptyText: string
}

export const storageBarLabels: StorageBarLabels = {
  freeLabel: "Free",
  emptyText: "Nothing stored",
}

export const defaultMinSegmentPercent = 1

export interface StorageLayout {
  widths: number[]
  free: number
  freeBytes: number
  over: boolean
}

function clean(value: number): number {
  return Number.isFinite(value) && value > 0 ? value : 0
}

export function storageLayout(
  values: readonly number[],
  total: number,
  minPercent: number = defaultMinSegmentPercent,
): StorageLayout {
  const sizes = values.map(clean)
  const sum = sizes.reduce((a, b) => a + b, 0)
  const capacity = clean(total)
  const scale = Math.max(capacity, sum)
  if (scale <= 0) return { widths: sizes.map(() => 0), free: capacity > 0 ? 100 : 0, freeBytes: capacity, over: false }
  const raw = sizes.map((size) => (size / scale) * 100)
  const shown = raw.filter((width) => width > 0).length
  const floor = shown === 0 ? 0 : Math.min(Math.max(0, clean(minPercent)), 100 / shown)
  const used = raw.reduce((a, b) => a + b, 0)
  const target = Math.min(100, Math.max(used, shown * floor))
  const widths = raw.map((width) => (width > 0 ? Math.max(width, floor) : 0))
  const extra = widths.reduce((a, b) => a + b, 0) - target
  const pool = widths.reduce((acc, width) => acc + Math.max(0, width - floor), 0)
  const fitted =
    extra > 0 && pool > 0
      ? widths.map((width) => (width > floor ? width - (extra * (width - floor)) / pool : width))
      : widths
  return {
    widths: fitted,
    free: Math.max(0, 100 - fitted.reduce((a, b) => a + b, 0)),
    freeBytes: Math.max(0, capacity - sum),
    over: sum > capacity,
  }
}

export interface StorageBarProps extends Omit<ComponentProps<"section">, "children"> {
  label: string
  total: number
  segments: readonly StorageSegment[]
  format?: (bytes: number) => string
  loading?: boolean
  minSegmentPercent?: number
  freeLabel?: string
  emptyText?: string
}

function StorageBar({
  label,
  total,
  segments,
  format = formatBytes,
  loading = false,
  minSegmentPercent = defaultMinSegmentPercent,
  freeLabel = storageBarLabels.freeLabel,
  emptyText = storageBarLabels.emptyText,
  className,
  ...props
}: StorageBarProps) {
  if (loading) {
    return (
      <section
        data-slot="storage-bar"
        aria-label={label}
        aria-busy
        className={cn("grid min-w-0 gap-3", className)}
        {...props}
      >
        <Skeleton className="h-3 w-full rounded-full" />
        <div className="grid min-w-0 gap-2">
          <Skeleton className="w-2/3" />
          <Skeleton className="w-1/2" />
          <Skeleton className="w-3/5" />
        </div>
      </section>
    )
  }
  const layout = storageLayout(
    segments.map((segment) => segment.bytes),
    total,
    minSegmentPercent,
  )
  const shown = segments.map((segment, index) => ({
    segment,
    index,
    tone: tones[segment.tone ?? cycle[index % cycle.length] ?? "chart-1"],
    width: layout.widths[index] ?? 0,
  }))
  const hasFree = clean(total) > 0 && !layout.over
  const parts = shown.map(({ segment }) => `${segment.label} ${format(clean(segment.bytes))}`)
  if (hasFree) parts.push(`${freeLabel} ${format(layout.freeBytes)}`)
  const barText = parts.length === 0 ? emptyText : parts.join(", ")
  return (
    <section data-slot="storage-bar" aria-label={label} className={cn("grid min-w-0 gap-3", className)} {...props}>
      <div
        data-slot="storage-bar-track"
        role="img"
        aria-label={`${label}: ${barText}`}
        className="flex h-3 w-full min-w-0 overflow-hidden rounded-full bg-muted"
      >
        {shown
          .filter(({ width }) => width > 0)
          .map(({ segment, tone, width }, drawn) => (
            <span
              key={segment.id}
              data-slot="storage-bar-segment"
              className={cn("h-full shrink-0", drawn > 0 && "border-s border-background", tone)}
              style={{ width: `${width}%` }}
            />
          ))}
      </div>
      {shown.length === 0 && !hasFree ? (
        <p data-slot="storage-bar-empty" className="text-sm text-muted-foreground">
          {emptyText}
        </p>
      ) : (
        <ul data-slot="storage-bar-legend" className="grid min-w-0 gap-2">
          {shown.map(({ segment, tone }) => (
            <li
              key={segment.id}
              data-slot="storage-bar-item"
              className="grid min-w-0 grid-cols-[auto_minmax(0,1fr)_auto] items-baseline gap-x-2 text-sm"
            >
              <span aria-hidden className={cn("size-2.5 self-center rounded-2xs", tone)} />
              <span className="grid min-w-0">
                <span dir="auto" title={segment.label} className="truncate">
                  {segment.label}
                </span>
                {segment.detail ? (
                  <span dir="auto" className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
                    {segment.detail}
                  </span>
                ) : null}
              </span>
              <span className="text-end font-semibold tabular-nums">{format(clean(segment.bytes))}</span>
            </li>
          ))}
          {hasFree ? (
            <li
              data-slot="storage-bar-free"
              className="grid min-w-0 grid-cols-[auto_minmax(0,1fr)_auto] items-baseline gap-x-2 text-sm"
            >
              <span aria-hidden className="size-2.5 self-center rounded-2xs bg-muted ring-1 ring-border ring-inset" />
              <span dir="auto" className="truncate text-muted-foreground">
                {freeLabel}
              </span>
              <span className="text-end tabular-nums text-muted-foreground">{format(layout.freeBytes)}</span>
            </li>
          ) : null}
        </ul>
      )}
    </section>
  )
}

export { StorageBar }
