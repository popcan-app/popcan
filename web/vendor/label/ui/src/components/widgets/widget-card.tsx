import { Bot, CircleAlert } from "lucide-react"
import { motion } from "motion/react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { spring } from "../../motion/tokens"
import { Button, type ButtonProps } from "../button"
import { ratioOf } from "../meter"
import { Skeleton } from "../skeleton"
import { StatusDot, type Status } from "../status-dot"
import { WidgetRing } from "./widget-tiles"
import { accentVars, shownTone, toneClasses, type WidgetAccent, type WidgetTone } from "./accent"
import { ringDash } from "./chart-path"
import { flatSurface, type WidgetColor } from "./flat"
import { updatedText, type UpdatedTextLabels } from "./format"

const sizes = {
  s: "",
  m: "col-span-2",
  l: "col-span-2 row-span-2",
  w: "col-span-full",
} as const

export type WidgetSize = keyof typeof sizes

export interface WidgetCardProps extends Omit<ComponentProps<"article">, "title"> {
  headingAs?: "h2" | "h3" | "h4"
  title: string
  icon?: ReactNode
  tone?: WidgetTone
  accent?: WidgetAccent
  /** One flat colour for the whole card. It wins over `tone` and `accent`; icons of the header and the maker are left out. */
  flat?: WidgetColor
  size?: WidgetSize
  tile?: boolean
  hideHeader?: boolean
  menu?: ReactNode
  menuShown?: boolean
  badge?: ReactNode
  aside?: ReactNode
  mono?: boolean
  flush?: boolean
  maker?: string
  updated?: string
  makerLabel?: (maker: string, updated?: string) => string
  loading?: boolean
  error?: ReactNode
  footer?: ReactNode
}

export interface WidgetCardLabels {
  makerLabel: (maker: string, updated?: string) => string
}

export const widgetCardLabels: WidgetCardLabels = {
  makerLabel: (maker, updated) => (updated ? `Made by ${maker}, updated ${updated}` : `Made by ${maker}`),
}

function WidgetCard({
  title,
  icon,
  tone = "plain",
  accent = "primary",
  flat: flatColor,
  size = "s",
  tile = false,
  hideHeader = false,
  menu,
  menuShown = false,
  badge,
  aside,
  mono = false,
  flush = false,
  maker,
  updated,
  makerLabel = widgetCardLabels.makerLabel,
  loading = false,
  error,
  footer,
  headingAs: Heading = "h3",
  className,
  style,
  children,
  ...props
}: WidgetCardProps) {
  const flat = flush ? undefined : flatSurface(flatColor)
  const toneShown = shownTone(tone, accent)
  const hasError = error !== undefined && error !== null && error !== false && error !== ""
  const makerText = maker ? makerLabel(maker, updated) : undefined
  const corner = Boolean(menu || badge || (makerText && !flat))
  return (
    <article
      data-slot="widget-card"
      data-tone={flat ? "flat" : toneShown}
      data-flat={flat ? "" : undefined}
      data-accent={accent}
      data-size={size}
      data-flush={flush || undefined}
      data-tile={tile || undefined}
      aria-label={title}
      aria-busy={loading || undefined}
      className={cn(
        "group/widget squircle relative isolate flex min-h-0 min-w-0 flex-col gap-0.5 overflow-hidden p-3.5 shadow-tile",
        flat ? cn("rounded-widget", flat.className) : cn("rounded-3xl", accentVars[accent], toneClasses[toneShown]),
        flush && "bg-transparent bg-none p-0 shadow-none",
        tile && "min-h-29.5 justify-between",
        sizes[size],
        className,
      )}
      style={flat ? { ...flat.style, ...style } : style}
      {...props}
    >
      {flat && makerText && <span className="sr-only">{makerText}</span>}
      {corner && (
        <div
          data-slot="widget-card-menu"
          className={cn("absolute end-2 top-2 z-10 flex items-center gap-0.5", flush && "end-2.5 top-2.5")}
        >
          {badge}
          {makerText && !flat && (
            <span
              data-slot="widget-card-maker"
              role="img"
              aria-label={makerText}
              title={makerText}
              className="grid size-5 place-items-center rounded-full text-agent opacity-70 group-data-flush/widget:text-paper group-data-[tone=solid]/widget:text-current [&_svg]:size-3.5"
            >
              <Bot aria-hidden />
            </span>
          )}
          {menu && (
            <span
              data-slot="widget-card-menu-button"
              data-shown={menuShown || undefined}
              className="flex opacity-0 transition-opacity group-focus-within/widget:opacity-100 group-hover/widget:opacity-100 data-shown:opacity-100 motion-reduce:transition-none pointer-coarse:opacity-100 [&_button]:bg-glass [&_button]:backdrop-blur-sm group-data-[tone=solid]/widget:[&_button]:text-current group-data-flat/widget:[&_button]:bg-surface group-data-flat/widget:[&_button]:text-foreground"
            >
              {menu}
            </span>
          )}
        </div>
      )}
      {!hideHeader && (
        <header
          data-slot="widget-card-header"
          className={cn("flex min-w-0 items-center gap-1.5 text-label", corner && "pe-7")}
        >
          {icon && !flat && (
            <span aria-hidden className="flex shrink-0 text-(--wa-ink) [&_svg]:size-3.5">
              {icon}
            </span>
          )}
          <Heading
            className={cn("min-w-0 truncate font-semibold text-(--wa-title)", mono && "font-mono")}
            title={title}
            dir="auto"
          >
            {title}
          </Heading>
          {aside && <span className="flex min-w-0 shrink-0 items-center gap-1">{aside}</span>}
        </header>
      )}
      <div data-slot="widget-card-body" className="flex min-h-0 min-w-0 flex-1 flex-col gap-0.5">
        {loading ? (
          <div className="mt-2 grid min-w-0 gap-2">
            <Skeleton className="h-8 w-2/3 bg-(--wa-track)" />
            <Skeleton className="w-full bg-(--wa-track)" />
            <Skeleton className="w-1/2 bg-(--wa-track)" />
          </div>
        ) : hasError ? (
          <p
            data-slot="widget-card-error"
            className="mt-2 flex min-w-0 items-start gap-1.5 text-sm text-danger group-data-flat/widget:text-(--wa-ink) [overflow-wrap:anywhere] [&_svg]:mt-0.5 [&_svg]:size-3.5 [&_svg]:shrink-0"
          >
            <CircleAlert aria-hidden />
            <span className="min-w-0">{error}</span>
          </p>
        ) : (
          children
        )}
      </div>
      {footer && (
        <footer data-slot="widget-card-footer" className="flex min-w-0 flex-wrap items-center gap-2">
          {footer}
        </footer>
      )}
    </article>
  )
}

export interface WidgetPictureProps extends ComponentProps<"div"> {
  /** What the picture says. Without it the content speaks for itself. */
  label?: string
}

function WidgetPicture({ label, className, ...props }: WidgetPictureProps) {
  return (
    <div
      data-slot="widget-picture"
      role={label ? "img" : undefined}
      aria-label={label}
      className={cn(
        "-mx-3.5 mt-auto -mb-3.5 min-w-0 bg-(--wa-panel,var(--wa-track)) px-3.5 py-3 group-has-[[data-slot=widget-card-footer]]/widget:mb-2",
        className,
      )}
      {...props}
    />
  )
}

function WidgetText({ className, ...props }: ComponentProps<"p">) {
  return (
    <p
      data-slot="widget-text"
      dir="auto"
      className={cn(
        "mt-1 line-clamp-4 min-w-0 text-title leading-snug font-medium tracking-tight [overflow-wrap:anywhere]",
        className,
      )}
      {...props}
    />
  )
}

export type WidgetStatVariant = "widget" | "tile"

export interface WidgetStatProps extends Omit<ComponentProps<"div">, "children"> {
  value: ReactNode
  unit?: ReactNode
  delta?: ReactNode
  caption?: ReactNode
  variant?: WidgetStatVariant
  aside?: ReactNode
}

function WidgetStat({ value, unit, delta, caption, variant = "widget", aside, className, ...props }: WidgetStatProps) {
  const tile = variant === "tile"
  return (
    <div
      data-slot="widget-stat"
      data-variant={variant}
      className={cn("grid min-w-0", tile ? "mt-auto gap-1" : "mt-1.5 gap-0.5", className)}
      {...props}
    >
      <div className={cn("flex min-w-0 gap-2", tile ? "items-end justify-between" : "items-baseline")}>
        <p className="flex min-w-0 items-baseline gap-1.5">
          <span
            className={cn(
              "min-w-0 truncate font-semibold tracking-tighter tabular-nums",
              tile ? "text-[1.875rem] leading-[1.15]" : "text-[2.125rem] leading-[1.15]",
            )}
          >
            {value}
          </span>
          {unit && <span className="shrink-0 text-sm font-medium text-(--wa-muted)">{unit}</span>}
        </p>
        {aside && (
          <span data-slot="widget-stat-aside" className="flex shrink-0 items-center">
            {aside}
          </span>
        )}
      </div>
      {(delta || caption) && (
        <p className="flex min-w-0 flex-wrap items-baseline gap-x-1.5 text-xs text-(--wa-muted)">
          {delta && <span className="font-semibold text-(--wa-ink) tabular-nums">{delta}</span>}
          {caption && <span className="min-w-0 [overflow-wrap:anywhere]">{caption}</span>}
        </p>
      )}
    </div>
  )
}

export type WidgetProgressVariant = "ring" | "mini"

export interface WidgetProgressProps extends Omit<ComponentProps<"div">, "children"> {
  value: number
  max?: number
  label: string
  valueText?: string
  suffix?: string
  caption?: ReactNode
  variant?: WidgetProgressVariant
}

const ringRadius = 42

function meterNow(value: number, max: number): number {
  if (!Number.isFinite(value) || !Number.isFinite(max) || max <= 0) return 0
  return Math.min(max, Math.max(0, value))
}

function WidgetProgress({
  value,
  max = 100,
  label,
  valueText,
  suffix,
  caption,
  variant = "ring",
  className,
  ...props
}: WidgetProgressProps) {
  if (variant === "mini") {
    return (
      <WidgetRing
        data-slot="widget-progress"
        data-variant="mini"
        role="meter"
        value={value}
        max={max}
        label={label}
        aria-valuemin={0}
        aria-valuemax={Number.isFinite(max) && max > 0 ? max : 0}
        aria-valuenow={meterNow(value, max)}
        aria-valuetext={valueText}
        className={cn("size-8", className)}
      />
    )
  }
  const ratio = ratioOf(value, max)
  const { length, filled } = ringDash(ratio, ringRadius)
  const safeMax = Number.isFinite(max) && max > 0 ? max : 0
  return (
    <div
      data-slot="widget-progress"
      className={cn("flex min-h-0 min-w-0 flex-1 flex-col items-center gap-1", className)}
      {...props}
    >
      <div
        role="meter"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={safeMax}
        aria-valuenow={meterNow(value, max)}
        aria-valuetext={valueText}
        className="relative grid min-h-0 w-full flex-1 place-items-center"
      >
        <svg viewBox="0 0 100 100" aria-hidden className="absolute h-full max-h-28 -rotate-90 rtl:scale-y-[-1]">
          <circle cx="50" cy="50" r={ringRadius} strokeWidth="9" className="fill-none stroke-(--wa-track)" />
          <motion.circle
            cx="50"
            cy="50"
            r={ringRadius}
            strokeWidth="9"
            strokeLinecap="round"
            strokeDasharray={length}
            initial={false}
            animate={{ strokeDashoffset: length - filled }}
            transition={spring.ui}
            className="fill-none stroke-(--wa-ink)"
          />
        </svg>
        {valueText && (
          <span aria-hidden className="relative text-[1.625rem] font-semibold tracking-tight tabular-nums">
            {valueText}
            {suffix && (
              <small className="text-base font-semibold opacity-70 group-data-flat/widget:opacity-100">{suffix}</small>
            )}
          </span>
        )}
      </div>
      {caption && (
        <div className="flex max-w-full min-w-0 justify-center truncate text-xs font-semibold" dir="auto">
          {caption}
        </div>
      )}
    </div>
  )
}

export interface WidgetTierProps extends Omit<ComponentProps<"div">, "children"> {
  name: string
  value: number
  max?: number
  label: string
  next?: ReactNode
}

function WidgetTier({ name, value, max = 100, label, next, className, ...props }: WidgetTierProps) {
  const ratio = ratioOf(value, max)
  const safeMax = Number.isFinite(max) && max > 0 ? max : 0
  return (
    <div data-slot="widget-tier" className={cn("mt-1 grid min-w-0 gap-1.5", className)} {...props}>
      <p className="min-w-0 truncate text-base font-semibold" title={name} dir="auto">
        {name}
      </p>
      <div
        role="meter"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={safeMax}
        aria-valuenow={meterNow(value, max)}
        className="block h-1.5 w-full min-w-0 overflow-hidden rounded-full bg-(--wa-track)"
      >
        <motion.span
          initial={false}
          animate={{ scaleX: ratio }}
          transition={spring.ui}
          className="block h-full origin-left rounded-full bg-(--wa-ink) rtl:origin-right"
        />
      </div>
      {next && <p className="min-w-0 text-2xs text-(--wa-muted) [overflow-wrap:anywhere]">{next}</p>}
    </div>
  )
}

export interface WidgetListItem {
  id: string
  title: string
  detail?: string
  value?: string
  status?: Status
  statusLabel?: string
  image?: string
}

export interface WidgetListProps extends Omit<ComponentProps<"div">, "children"> {
  items: readonly WidgetListItem[]
  maxItems?: number
  moreLabel?: (hidden: number) => string
  empty?: ReactNode
  mono?: boolean
}

export interface WidgetListLabels {
  moreLabel: (hidden: number) => string
  empty: string
}

export const widgetListLabels: WidgetListLabels = {
  moreLabel: (hidden) => `+${hidden} more`,
  empty: "Nothing here",
}

function WidgetList({
  items,
  maxItems = 4,
  moreLabel = widgetListLabels.moreLabel,
  empty = widgetListLabels.empty,
  mono = false,
  className,
  ...props
}: WidgetListProps) {
  const cap = Math.max(0, Math.floor(Number.isFinite(maxItems) ? maxItems : 4))
  const shown = items.slice(0, cap)
  const hidden = items.length - shown.length
  if (items.length === 0) {
    return (
      <div data-slot="widget-list" data-empty="" className={cn("mt-2 min-w-0", className)} {...props}>
        <p className="min-w-0 text-sm text-(--wa-muted) [overflow-wrap:anywhere]">{empty}</p>
      </div>
    )
  }
  return (
    <div data-slot="widget-list" className={cn("mt-2 grid min-w-0 gap-2", className)} {...props}>
      <ul className="grid min-w-0 gap-2">
        {shown.map((item) => (
          <li
            key={item.id}
            data-slot="widget-list-item"
            className="grid min-h-8 min-w-0 grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-2.5"
          >
            {item.image ? (
              <img
                data-slot="widget-list-image"
                src={item.image}
                alt=""
                loading="lazy"
                decoding="async"
                referrerPolicy="no-referrer"
                className="size-8 shrink-0 rounded-lg bg-(--wa-track) object-cover"
              />
            ) : (
              <StatusDot
                status={item.status ?? "off"}
                label={item.statusLabel ?? null}
                className="group-data-flat/widget:ring-2 group-data-flat/widget:ring-surface"
              />
            )}
            <span className="grid min-w-0 leading-tight">
              <span className={cn("truncate text-xs font-medium", mono && "font-mono")} title={item.title} dir="auto">
                {item.title}
              </span>
              {item.detail && (
                <span className="truncate text-2xs text-(--wa-muted)" title={item.detail} dir="auto">
                  {item.detail}
                </span>
              )}
            </span>
            {(item.value || (item.image && item.status)) && (
              <span className="flex min-w-0 items-center gap-1.5">
                {item.image && item.status && <StatusDot status={item.status} label={item.statusLabel ?? null} />}
                {item.value && (
                  <span
                    className="max-w-24 truncate text-xs text-(--wa-muted) tabular-nums"
                    title={item.value}
                    dir="auto"
                  >
                    {item.value}
                  </span>
                )}
              </span>
            )}
          </li>
        ))}
      </ul>
      {hidden > 0 && <p className="text-2xs text-(--wa-muted) tabular-nums">{moreLabel(hidden)}</p>}
    </div>
  )
}

export interface WidgetImageProps extends Omit<ComponentProps<"img">, "alt"> {
  alt: string
}

function WidgetImage({ alt, className, ...props }: WidgetImageProps) {
  return (
    <img
      data-slot="widget-image"
      alt={alt}
      loading="lazy"
      decoding="async"
      className={cn("mt-1 block min-h-0 w-full min-w-0 flex-1 rounded-xl bg-(--wa-track) object-cover", className)}
      {...props}
    />
  )
}

function WidgetButton({ className, size = "sm", ...props }: ButtonProps) {
  return (
    <Button
      data-slot="widget-button"
      size={size}
      className={cn(
        "mt-auto max-w-full self-start group-data-flat/widget:bg-(--wa-ink)! group-data-flat/widget:text-(--wa-bg)! group-data-flat/widget:shadow-none",
        className,
      )}
      {...props}
    />
  )
}

function WidgetRow({ className, ...props }: ComponentProps<"div">) {
  return (
    <div data-slot="widget-row" className={cn("flex min-w-0 flex-wrap items-center gap-2", className)} {...props} />
  )
}

function WidgetDivider({ className, ...props }: Omit<ComponentProps<"hr">, "children">) {
  return <hr data-slot="widget-divider" className={cn("my-1.5 h-px border-0 bg-(--wa-track)", className)} {...props} />
}

export interface WidgetUpdatedProps extends ComponentProps<"p"> {
  at?: number
  now?: number
  by?: ReactNode
  labels?: Partial<WidgetUpdatedLabels>
}

export type WidgetUpdatedLabels = UpdatedTextLabels

export const widgetUpdatedLabels: WidgetUpdatedLabels = {
  justNow: "Updated just now",
  minutes: (count) => `Updated ${count} min ago`,
  hours: (count) => `Updated ${count} h ago`,
  days: (count) => `Updated ${count} d ago`,
  longAgo: "Updated long ago",
}

function WidgetUpdated({ at, now, by, labels, className, children, ...props }: WidgetUpdatedProps) {
  const text =
    children ??
    (at !== undefined && now !== undefined ? updatedText(at, now, { ...widgetUpdatedLabels, ...labels }) : null)
  if (!text && !by) return null
  return (
    <p
      data-slot="widget-updated"
      className={cn(
        "mt-auto flex min-w-0 flex-wrap items-center gap-x-1.5 pt-1.5 text-2xs text-(--wa-muted) tabular-nums",
        className,
      )}
      {...props}
    >
      {by && <span className="min-w-0 truncate">{by}</span>}
      {by && text && <span aria-hidden>·</span>}
      {text && <span className="min-w-0">{text}</span>}
    </p>
  )
}

export {
  WidgetButton,
  WidgetCard,
  WidgetDivider,
  WidgetImage,
  WidgetList,
  WidgetPicture,
  WidgetProgress,
  WidgetRow,
  WidgetStat,
  WidgetText,
  WidgetTier,
  WidgetUpdated,
}
