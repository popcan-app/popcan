import { ChevronRight } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { ratioOf } from "../meter"
import { accentVars, type WidgetAccent } from "./accent"

export interface WidgetCaptionProps extends Omit<ComponentProps<"div">, "title"> {
  title: string
  detail?: ReactNode
}

function WidgetCaption({ title, detail, className, ...props }: WidgetCaptionProps) {
  return (
    <div
      data-slot="widget-caption"
      className={cn("mt-auto flex min-w-0 items-baseline gap-1.5 pt-1.5 text-xs", className)}
      {...props}
    >
      <b className="min-w-0 truncate font-semibold" title={title} dir="auto">
        {title}
      </b>
      {detail && <span className="shrink-0 truncate text-(--wa-muted)">{detail}</span>}
    </div>
  )
}

export interface WidgetRingProps extends Omit<ComponentProps<"span">, "children"> {
  value: number
  max?: number
  label: string
}

function WidgetRing({ value, max = 100, label, className, style, ...props }: WidgetRingProps) {
  const ratio = ratioOf(value, max)
  return (
    <span
      data-slot="widget-ring"
      role="img"
      aria-label={label}
      className={cn(
        "block size-7.5 shrink-0 rounded-full",
        "[mask:radial-gradient(circle,transparent_9px,black_9.5px)]",
        "bg-[conic-gradient(var(--wa)_calc(var(--p)*1%),var(--wa-track)_0)] rtl:-scale-x-100",
        className,
      )}
      style={{ ...style, ["--p" as string]: String(Math.round(ratio * 1000) / 10) }}
      {...props}
    />
  )
}

export interface WidgetCtaProps extends Omit<ComponentProps<"div">, "children"> {
  icon: ReactNode
  text: string
  action: string
  onAction?: () => void
}

function WidgetCta({ icon, text, action, onAction, className, ...props }: WidgetCtaProps) {
  return (
    <div data-slot="widget-cta" className={cn("flex min-h-0 min-w-0 flex-1 flex-col gap-1.5", className)} {...props}>
      <span
        aria-hidden
        className="squircle grid size-11 shrink-0 place-items-center rounded-2xl bg-(--wa-ink)/20 group-data-flat/widget:hidden [&_svg]:size-5.5"
      >
        {icon}
      </span>
      <b className="mt-auto line-clamp-2 min-w-0 text-md leading-tight font-semibold tracking-tight" dir="auto">
        {text}
      </b>
      <button
        type="button"
        onClick={onAction}
        className="inline-flex min-h-7.5 max-w-full items-center justify-center gap-1 self-start rounded-full bg-(--on-wa) px-3 text-sm font-semibold text-(--wa) shadow-raise outline-hidden group-data-flat/widget:text-(--wa-bg) group-data-flat/widget:shadow-none focus-visible:ring-3 focus-visible:ring-(--on-wa)/50 [&_svg]:size-3.5 [&_svg]:shrink-0 rtl:[&_svg]:-scale-x-100"
      >
        <span className="min-w-0 truncate">{action}</span>
        <ChevronRight aria-hidden />
      </button>
    </div>
  )
}

export interface WidgetShortcut {
  id: string
  label: string
  icon: ReactNode
  accent?: WidgetAccent
  title?: string
}

export interface WidgetShortcutsProps extends Omit<ComponentProps<"div">, "children"> {
  items: readonly WidgetShortcut[]
  onRun?: (id: string) => void
  maxItems?: number
}

function WidgetShortcuts({ items, onRun, maxItems = 4, className, ...props }: WidgetShortcutsProps) {
  const cap = Math.max(0, Math.floor(Number.isFinite(maxItems) ? maxItems : 4))
  return (
    <div
      data-slot="widget-shortcuts"
      className={cn("grid min-w-0 flex-1 grid-cols-4 items-center gap-1.5", className)}
      {...props}
    >
      {items.slice(0, cap).map((item) => (
        <button
          key={item.id}
          type="button"
          title={item.title}
          onClick={() => onRun?.(item.id)}
          className={cn(
            "group/shortcut grid min-w-0 justify-items-center gap-1.5 rounded-xl py-1 text-xs font-medium outline-hidden focus-visible:ring-3 focus-visible:ring-ring/40",
            item.accent && accentVars[item.accent],
          )}
        >
          <span
            aria-hidden
            className="squircle grid size-11.5 place-items-center rounded-2xl bg-[color-mix(in_oklab,var(--wa)_15%,var(--color-surface))] text-(--wa) inset-ring-[0.5px] inset-ring-(--wa)/25 group-hover/shortcut:bg-[color-mix(in_oklab,var(--wa)_22%,var(--color-surface))] group-data-flat/widget:bg-(--wa-panel)! group-data-flat/widget:text-(--wa-ink) group-data-flat/widget:inset-ring-0 [&_svg]:size-5"
          >
            {item.icon}
          </span>
          <span className="max-w-full min-w-0 truncate" dir="auto">
            {item.label}
          </span>
        </button>
      ))}
    </div>
  )
}

export interface WidgetShot {
  id: string
  label: string
  src?: string
  failed?: boolean
}

export interface WidgetGalleryProps extends Omit<ComponentProps<"div">, "children"> {
  items: readonly WidgetShot[]
  onOpen?: (id: string) => void
  failedLabel?: string
  maxItems?: number
}

export interface WidgetGalleryLabels {
  failedLabel: string
}

export const widgetGalleryLabels: WidgetGalleryLabels = {
  failedLabel: "Failed",
}

function WidgetGallery({
  items,
  onOpen,
  failedLabel = widgetGalleryLabels.failedLabel,
  maxItems = 24,
  className,
  ...props
}: WidgetGalleryProps) {
  const cap = Math.max(0, Math.floor(Number.isFinite(maxItems) ? maxItems : 24))
  return (
    <div
      data-slot="widget-gallery"
      className={cn(
        "-mx-3.5 -mb-3.5 mt-1.5 grid min-h-0 min-w-0 flex-1 auto-cols-[minmax(9.375rem,1fr)] grid-flow-col gap-1 overflow-x-auto px-3.5 pb-3.5 [scrollbar-width:none]",
        className,
      )}
      {...props}
    >
      {items.slice(0, cap).map((item) => (
        <button
          key={item.id}
          type="button"
          aria-label={item.failed ? `${item.label}, ${failedLabel}` : item.label}
          onClick={() => onOpen?.(item.id)}
          className="squircle relative block min-h-0 min-w-0 overflow-hidden rounded-2xl bg-surface-2 outline-hidden focus-visible:ring-3 focus-visible:ring-ring/40"
        >
          {item.src && (
            <img
              src={item.src}
              alt=""
              loading="lazy"
              decoding="async"
              draggable={false}
              className="absolute inset-0 size-full object-cover"
            />
          )}
          {item.failed && (
            <span
              aria-hidden
              className="absolute start-2 top-2 rounded-full bg-danger px-1.75 text-2xs font-semibold text-danger-foreground"
            >
              {failedLabel}
            </span>
          )}
          <span
            aria-hidden
            className="absolute inset-x-0 bottom-0 truncate bg-linear-to-b from-transparent to-stage/45 group-data-flat/widget:bg-stage group-data-flat/widget:bg-none px-2.5 pt-4 pb-1.75 text-start text-xs font-medium text-stage-foreground"
            dir="auto"
          >
            {item.label}
          </span>
        </button>
      ))}
    </div>
  )
}

export { WidgetCaption, WidgetCta, WidgetGallery, WidgetRing, WidgetShortcuts }
