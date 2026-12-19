import { ArrowDownRight, ArrowRight, ArrowUpRight } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import type { DeltaDirection } from "./format"
import { sparklinePath } from "./sparkline"

export type KpiTone = "neutral" | "primary" | "ok" | "warn" | "danger" | "agent"

export interface KpiDelta {
  value: string
  direction: DeltaDirection
  tone?: KpiTone
  text?: string
}

const directionIcons = { up: ArrowUpRight, down: ArrowDownRight, flat: ArrowRight } as const

const toneText: Record<KpiTone, string> = {
  neutral: "text-muted-foreground",
  primary: "text-primary",
  ok: "text-ok",
  warn: "text-warn",
  danger: "text-danger",
  agent: "text-agent",
}

const toneStroke: Record<KpiTone, string> = {
  neutral: "stroke-muted-foreground",
  primary: "stroke-primary",
  ok: "stroke-ok",
  warn: "stroke-warn",
  danger: "stroke-danger",
  agent: "stroke-agent",
}

const toneFill: Record<KpiTone, string> = {
  neutral: "fill-muted-foreground/15",
  primary: "fill-primary/15",
  ok: "fill-ok/15",
  warn: "fill-warn/15",
  danger: "fill-danger/15",
  agent: "fill-agent/15",
}

const toneDot: Record<KpiTone, string> = {
  neutral: "bg-muted-foreground",
  primary: "bg-primary",
  ok: "bg-ok",
  warn: "bg-warn",
  danger: "bg-danger",
  agent: "bg-agent",
}

const sparkSize = { width: 120, height: 32 } as const

export interface SparklineProps extends Omit<ComponentProps<"span">, "children"> {
  values: readonly number[]
  label?: string
  tone?: KpiTone
  area?: boolean
}

function Sparkline({ values, label, tone = "primary", area = true, className, ...props }: SparklineProps) {
  const geometry = sparklinePath(values, sparkSize)
  if (!geometry) return null
  return (
    <span
      data-slot="sparkline"
      data-flat={geometry.flat || undefined}
      role={label ? "img" : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
      className={cn("relative block h-8 w-full rtl:-scale-x-100", className)}
      {...props}
    >
      <svg
        data-slot="sparkline-svg"
        viewBox={`0 0 ${sparkSize.width} ${sparkSize.height}`}
        preserveAspectRatio="none"
        aria-hidden
        className="absolute inset-0 size-full overflow-visible"
      >
        {area && geometry.area && <path d={geometry.area} className={cn("stroke-none", toneFill[tone])} />}
        <path
          d={geometry.line}
          vectorEffect="non-scaling-stroke"
          strokeWidth={2}
          strokeLinejoin="round"
          strokeLinecap="round"
          className={cn("fill-none", toneStroke[tone])}
        />
      </svg>
      <span
        data-slot="sparkline-dot"
        aria-hidden
        className={cn("absolute size-1.5 -translate-1/2 rounded-full ring-2 ring-surface", toneDot[tone])}
        style={{
          left: `${(geometry.last.x / sparkSize.width) * 100}%`,
          top: `${(geometry.last.y / sparkSize.height) * 100}%`,
        }}
      />
    </span>
  )
}

export interface KpiTileProps extends Omit<ComponentProps<"section">, "children"> {
  label: string
  value: ReactNode
  hint?: ReactNode
  delta?: KpiDelta
  trend?: readonly number[]
  trendLabel?: string
  directionLabels?: Partial<Record<DeltaDirection, string>>
  tone?: KpiTone
  loading?: boolean
  children?: ReactNode
}

export interface KpiTileLabels {
  directionLabels: Record<DeltaDirection, string>
}

export const kpiTileLabels: KpiTileLabels = {
  directionLabels: { up: "Up", down: "Down", flat: "No change" },
}

function KpiTile({
  label,
  value,
  hint,
  delta,
  trend,
  trendLabel,
  directionLabels,
  tone = "primary",
  loading = false,
  className,
  children,
  ...props
}: KpiTileProps) {
  const DeltaIcon = delta ? directionIcons[delta.direction] : null
  return (
    <section
      role="group"
      data-slot="kpi-tile"
      aria-label={label}
      aria-busy={loading || undefined}
      className={cn(
        "squircle flex min-w-0 flex-col gap-0.5 rounded-xl bg-surface p-3 text-xs inset-ring inset-ring-border",
        className,
      )}
      {...props}
    >
      <span data-slot="kpi-tile-label" className="truncate text-muted-foreground" title={label}>
        {label}
      </span>
      {loading ? (
        <span
          data-slot="kpi-tile-skeleton"
          aria-hidden
          className="my-1 block h-5 w-2/3 rounded-sm bg-muted motion-safe:animate-pulse"
        />
      ) : (
        <span
          data-slot="kpi-tile-value"
          dir="auto"
          title={typeof value === "string" || typeof value === "number" ? String(value) : undefined}
          className="min-w-0 truncate text-xl font-semibold tracking-tight text-foreground tabular-nums"
        >
          {value}
        </span>
      )}
      {(delta || hint) && !loading && (
        <span className="flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-0.5">
          {delta && DeltaIcon && (
            <span
              data-slot="kpi-tile-delta"
              data-direction={delta.direction}
              className={cn(
                "inline-flex min-w-0 items-center gap-0.5 font-medium tabular-nums",
                toneText[delta.tone ?? "neutral"],
              )}
            >
              <DeltaIcon aria-hidden className="size-3.5 shrink-0 rtl:-scale-x-100" />
              <span className="sr-only">
                {delta.text ?? directionLabels?.[delta.direction] ?? kpiTileLabels.directionLabels[delta.direction]}
              </span>
              <span dir="auto" className="truncate">
                {delta.value}
              </span>
            </span>
          )}
          {hint && (
            <span
              data-slot="kpi-tile-hint"
              dir="auto"
              className="min-w-0 text-muted-foreground [overflow-wrap:anywhere]"
            >
              {hint}
            </span>
          )}
        </span>
      )}
      {trend && !loading && <Sparkline values={trend} label={trendLabel} tone={tone} className="mt-1.5" />}
      {children}
    </section>
  )
}

export { KpiTile, Sparkline }
