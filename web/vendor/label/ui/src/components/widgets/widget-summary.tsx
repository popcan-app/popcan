import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { accentVars, shownTone, toneClasses, type WidgetAccent, type WidgetTone } from "./accent"
import { barRects, fmt } from "./chart-path"

export interface WidgetSummaryProps extends Omit<ComponentProps<"button">, "title" | "value"> {
  title: string
  icon?: ReactNode
  value: string
  caption?: ReactNode
  captionTone?: "muted" | "danger"
  visual?: ReactNode
  accent?: WidgetAccent
  tone?: WidgetTone
}

function WidgetSummary({
  title,
  icon,
  value,
  caption,
  captionTone = "muted",
  visual,
  accent = "primary",
  tone = "plain",
  className,
  type = "button",
  ...props
}: WidgetSummaryProps) {
  const toneShown = shownTone(tone, accent)
  return (
    <button
      data-slot="widget-summary"
      data-tone={toneShown}
      data-accent={accent}
      type={type}
      className={cn(
        "group/widget squircle relative isolate flex min-h-29.5 min-w-0 flex-col justify-between gap-0.5 overflow-hidden rounded-3xl p-3.5 text-start shadow-tile outline-hidden",
        "transition-shadow not-disabled:hover:shadow-float focus-visible:ring-3 focus-visible:ring-ring/40 motion-reduce:transition-none",
        accentVars[accent],
        toneClasses[toneShown],
        className,
      )}
      {...props}
    >
      <span className="flex min-w-0 items-center gap-1.5 text-xs">
        {icon && (
          <span aria-hidden className="flex shrink-0 text-(--wa-ink) [&_svg]:size-3.5">
            {icon}
          </span>
        )}
        <b className="min-w-0 truncate font-semibold text-(--wa-title)" dir="auto">
          {title}
        </b>
      </span>
      <span className="mt-auto flex min-w-0 items-end justify-between gap-2">
        <b className="min-w-0 truncate text-3xl leading-[1.15] font-semibold tracking-tighter tabular-nums">{value}</b>
        {visual && <span className="flex shrink-0 items-end">{visual}</span>}
      </span>
      {caption && (
        <span
          className={cn(
            "min-w-0 truncate text-xs",
            captionTone === "danger" ? "font-medium text-danger" : "text-(--wa-muted)",
          )}
          dir="auto"
        >
          {caption}
        </span>
      )}
    </button>
  )
}

export interface WidgetMiniBarsProps extends Omit<ComponentProps<"span">, "children"> {
  values: readonly number[]
  label: string
  alert?: number
}

const maxMiniBars = 24

function WidgetMiniBars({ values, label, alert, className, ...props }: WidgetMiniBarsProps) {
  const rects = barRects(values.slice(-maxMiniBars), { width: 100, height: 100, minHeight: 8 })
  return (
    <span
      data-slot="widget-mini-bars"
      role="img"
      aria-label={label}
      className={cn("flex h-8 items-end gap-0.75", className)}
      {...props}
    >
      {rects.map((rect, index) => (
        <i
          key={rect.x}
          className={cn(
            "block w-1.25 rounded-xs",
            index === alert ? "bg-danger" : "bg-[color-mix(in_oklab,var(--wa)_55%,transparent)]",
          )}
          style={{ height: `${fmt(rect.height)}%` }}
        />
      ))}
    </span>
  )
}

export interface WidgetIconStackProps extends Omit<ComponentProps<"span">, "children"> {
  icons: readonly { id: string; icon: ReactNode }[]
  max?: number
}

function WidgetIconStack({ icons, max = 4, className, ...props }: WidgetIconStackProps) {
  return (
    <span data-slot="widget-icon-stack" aria-hidden className={cn("flex", className)} {...props}>
      {icons.slice(0, Math.max(0, max)).map((item) => (
        <span
          key={item.id}
          className="squircle -ms-2 grid size-6.5 place-items-center rounded-lg bg-surface text-(--wa) ring-2 ring-[color-mix(in_oklab,var(--wa)_13%,var(--color-surface))] first:ms-0 [&_svg]:size-3.5"
        >
          {item.icon}
        </span>
      ))}
    </span>
  )
}

export interface WidgetDeviceDot {
  id: string
  label: string
  icon: ReactNode
  on: boolean
}

export interface WidgetDeviceDotsProps extends Omit<ComponentProps<"span">, "children"> {
  devices: readonly WidgetDeviceDot[]
  max?: number
}

function WidgetDeviceDots({ devices, max = 5, className, ...props }: WidgetDeviceDotsProps) {
  return (
    <span data-slot="widget-device-dots" className={cn("flex gap-1", className)} {...props}>
      {devices.slice(0, Math.max(0, max)).map((device) => (
        <span
          key={device.id}
          role="img"
          aria-label={device.label}
          title={device.label}
          data-on={device.on || undefined}
          className={cn(
            "grid size-6 place-items-center rounded-lg [&_svg]:size-3.5",
            device.on
              ? "bg-[color-mix(in_oklab,var(--wa)_22%,transparent)] text-(--wa)"
              : "bg-muted text-muted-foreground",
          )}
        >
          {device.icon}
        </span>
      ))}
    </span>
  )
}

export { WidgetDeviceDots, WidgetIconStack, WidgetMiniBars, WidgetSummary }
