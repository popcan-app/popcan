import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { breakdownSlices, type BreakdownItem } from "./engagement-format"

const tones = {
  primary: "bg-primary",
  agent: "bg-agent",
  ok: "bg-ok",
  warn: "bg-warn",
  brand: "bg-brand",
  danger: "bg-danger",
  muted: "bg-muted-foreground",
} as const

export type SpendTone = keyof typeof tones

const cycle: SpendTone[] = ["primary", "agent", "ok", "warn", "brand", "danger"]

export interface SpendItem extends BreakdownItem {
  tone?: SpendTone
  detail?: string
  action?: ReactNode
}

export type SpendLegend = "rows" | "inline" | "none"

export const defaultSpendMaxItems = 6

export interface SpendBreakdownProps extends Omit<ComponentProps<"section">, "children"> {
  items: readonly SpendItem[]
  label: string
  format: (value: number) => string
  maxItems?: number
  otherLabel?: string
  emptyText?: string
  totalLabel?: string
  summary?: ReactNode
  variant?: "stacked" | "rows"
  legend?: SpendLegend
  showShares?: boolean
  capacity?: number
  freeLabel?: (free: string) => string
}

export interface SpendBreakdownLabels {
  otherLabel: string
  emptyText: string
  freeLabel: (free: string) => string
}

export const spendBreakdownLabels: SpendBreakdownLabels = {
  otherLabel: "Other",
  emptyText: "Nothing spent",
  freeLabel: (free) => `${free} free`,
}

const rowColumns = {
  base: "grid-cols-[auto_minmax(0,1fr)_auto]",
  share: "grid-cols-[auto_minmax(0,1fr)_auto_auto]",
  action: "grid-cols-[auto_minmax(0,1fr)_auto_auto]",
  both: "grid-cols-[auto_minmax(0,1fr)_auto_auto_auto]",
} as const

export function capacityWidths(values: readonly number[], capacity: number): number[] {
  if (!Number.isFinite(capacity) || capacity <= 0) return values.map(() => 0)
  let left = 100
  return values.map((value) => {
    const width = Math.min(left, Math.max(0, Number.isFinite(value) ? (value / capacity) * 100 : 0))
    left -= width
    return width
  })
}

function formatShare(share: number): string {
  return `${Number.isInteger(share) ? share.toFixed(0) : share.toFixed(1)}%`
}

function SpendBreakdown({
  items,
  label,
  format,
  maxItems = defaultSpendMaxItems,
  otherLabel = spendBreakdownLabels.otherLabel,
  emptyText = spendBreakdownLabels.emptyText,
  totalLabel,
  summary,
  variant = "stacked",
  legend = "rows",
  showShares = true,
  capacity,
  freeLabel = spendBreakdownLabels.freeLabel,
  className,
  ...props
}: SpendBreakdownProps) {
  const slices = breakdownSlices(items, maxItems, otherLabel)
  const total = slices.reduce((sum, slice) => sum + slice.value, 0)
  const empty = total <= 0
  const shown = slices.map((slice, index) => {
    const item = slice.other ? undefined : items[index]
    const tone = slice.other ? "muted" : (item?.tone ?? cycle[index % cycle.length] ?? "primary")
    return { slice, index, tone: tones[tone], detail: item?.detail, action: item?.action }
  })
  const shareText = slices.map((slice) => `${slice.label} ${formatShare(slice.share)}`).join(", ")
  if (variant === "rows") {
    return (
      <section
        role="group"
        data-slot="spend-breakdown"
        data-variant="rows"
        aria-label={label}
        className={cn("grid min-w-0 gap-2.5", className)}
        {...props}
      >
        {empty ? (
          <p data-slot="spend-breakdown-empty" className="text-sm text-muted-foreground">
            {emptyText}
          </p>
        ) : (
          <ul data-slot="spend-breakdown-legend" className="grid min-w-0 gap-2.5">
            {shown.map(({ slice, index, tone, detail }) => (
              <li
                key={index}
                data-slot="spend-breakdown-item"
                className="grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-baseline gap-x-2 gap-y-0.5 text-sm"
              >
                <span dir="auto" title={detail ? `${slice.label}, ${detail}` : slice.label} className="truncate">
                  {slice.label}
                </span>
                <span className="text-muted-foreground tabular-nums">
                  {formatShare(slice.share)}
                  <span className="sr-only">, {format(slice.value)}</span>
                </span>
                <span
                  data-slot="spend-breakdown-segment"
                  aria-hidden
                  className="col-span-2 block h-1 min-w-0 overflow-hidden rounded-full bg-muted"
                >
                  <span className={cn("block h-full rounded-full", tone)} style={{ width: `${slice.share}%` }} />
                </span>
              </li>
            ))}
          </ul>
        )}
      </section>
    )
  }
  const scaled = capacity !== undefined && Number.isFinite(capacity) && capacity > 0
  const widths = scaled
    ? capacityWidths(
        shown.map(({ slice }) => slice.value),
        capacity,
      )
    : shown.map(({ slice }) => slice.share)
  const free = scaled ? Math.max(0, capacity - total) : 0
  const valueText = slices.map((slice) => `${slice.label} ${format(slice.value)}`)
  const barText = scaled
    ? [...(empty ? [] : valueText), freeLabel(format(free))].join(", ")
    : empty
      ? emptyText
      : showShares
        ? shareText
        : valueText.join(", ")
  const anyAction = shown.some(({ action }) => action !== undefined && action !== null && action !== false)
  return (
    <section
      role="group"
      data-slot="spend-breakdown"
      aria-label={label}
      className={cn("grid min-w-0 gap-3", className)}
      {...props}
    >
      {summary !== undefined && summary !== null ? (
        <div data-slot="spend-breakdown-summary" className="min-w-0">
          {summary}
        </div>
      ) : (
        totalLabel && (
          <p data-slot="spend-breakdown-total" className="flex min-w-0 flex-wrap items-baseline gap-x-2 text-sm">
            <span dir="auto" className="min-w-0 text-muted-foreground">
              {totalLabel}
            </span>
            <span className="font-semibold tabular-nums">{format(total)}</span>
          </p>
        )
      )}
      <div
        data-slot="spend-breakdown-bar"
        role="img"
        aria-label={`${label}: ${barText}`}
        className="flex h-2 w-full min-w-0 gap-px overflow-hidden rounded-full bg-muted"
      >
        {(!empty || scaled) &&
          shown.map(({ index, tone }) =>
            (widths[index] ?? 0) > 0 ? (
              <span
                key={index}
                data-slot="spend-breakdown-segment"
                className={cn("h-full", tone)}
                style={{ width: `${widths[index]}%` }}
              />
            ) : null,
          )}
      </div>
      {legend === "none" ? null : empty ? (
        <p data-slot="spend-breakdown-empty" className="text-sm text-muted-foreground">
          {emptyText}
        </p>
      ) : legend === "inline" ? (
        <ul
          data-slot="spend-breakdown-legend"
          data-legend="inline"
          className="flex min-w-0 flex-wrap gap-x-4 gap-y-1.5"
        >
          {shown.map(({ slice, index, tone, detail }) => (
            <li
              key={index}
              data-slot="spend-breakdown-item"
              className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground"
            >
              <span aria-hidden className={cn("size-2 shrink-0 rounded-xs", tone)} />
              <span dir="auto" title={detail ? `${slice.label}, ${detail}` : slice.label} className="min-w-0 truncate">
                {slice.label}
              </span>
              {showShares && <span className="shrink-0 tabular-nums">{formatShare(slice.share)}</span>}
              <b className="shrink-0 font-semibold text-foreground tabular-nums">{format(slice.value)}</b>
            </li>
          ))}
        </ul>
      ) : (
        <ul data-slot="spend-breakdown-legend" className="grid min-w-0 gap-1.5">
          {shown.map(({ slice, index, tone, detail, action }) => (
            <li
              key={index}
              data-slot="spend-breakdown-item"
              className={cn(
                "grid min-w-0 items-center gap-x-2 text-sm",
                anyAction && "min-h-7.5",
                rowColumns[showShares ? (anyAction ? "both" : "share") : anyAction ? "action" : "base"],
              )}
            >
              <span aria-hidden className={cn("size-2.5 rounded-xs", tone)} />
              <span className="grid min-w-0">
                <span dir="auto" title={slice.label} className="truncate">
                  {slice.label}
                </span>
                {detail && (
                  <span dir="auto" title={detail} className="truncate text-xs text-muted-foreground">
                    {detail}
                  </span>
                )}
              </span>
              {showShares && <span className="text-muted-foreground tabular-nums">{formatShare(slice.share)}</span>}
              <span className="text-end font-semibold tabular-nums">{format(slice.value)}</span>
              {anyAction && (
                <span data-slot="spend-breakdown-action" className="flex min-w-0 justify-end">
                  {action}
                </span>
              )}
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

export { SpendBreakdown }
