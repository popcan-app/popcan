import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { areaPath, barRects, fmt, linePath, linePoints, stackedColumns } from "./chart-path"

export type WidgetChartKind = "line" | "spark" | "bar" | "stacked-bar"

export type WidgetChartTone = "primary" | "agent" | "ok" | "warn" | "brand" | "danger" | "muted"

export interface WidgetChartSeries {
  id: string
  label: string
  tone?: WidgetChartTone
  values: readonly number[]
}

export interface WidgetChartProps extends Omit<ComponentProps<"div">, "children"> {
  kind?: WidgetChartKind
  values?: readonly number[]
  series?: readonly WidgetChartSeries[]
  labels?: readonly string[]
  label: string
  bleed?: boolean
  empty?: string
  format?: (value: number) => string
  startLabel?: string
  endLabel?: string
  categoryHeader?: string
  totalHeader?: string
  legend?: boolean
}

export interface WidgetChartLabels {
  empty: string
  categoryHeader: string
  totalHeader: string
}

export const widgetChartLabels: WidgetChartLabels = {
  empty: "No data",
  categoryHeader: "Period",
  totalHeader: "Total",
}

const stackTones: Record<WidgetChartTone, string> = {
  primary: "bg-primary",
  agent: "bg-agent",
  ok: "bg-ok",
  warn: "bg-warn",
  brand: "bg-brand",
  danger: "bg-danger",
  muted: "bg-muted-foreground",
}

const stackCycle: WidgetChartTone[] = ["primary", "agent", "ok", "warn", "brand", "danger"]

const noValues: readonly number[] = []
const noSeries: readonly WidgetChartSeries[] = []

interface StackedBarsProps extends Omit<ComponentProps<"div">, "children"> {
  series: readonly WidgetChartSeries[]
  labels?: readonly string[]
  label: string
  empty: string
  format: (value: number) => string
  startLabel?: string
  endLabel?: string
  categoryHeader: string
  totalHeader: string
  legend: boolean
}

function StackedBars({
  series,
  labels,
  label,
  empty,
  format,
  startLabel,
  endLabel,
  categoryHeader,
  totalHeader,
  legend,
  className,
  ...props
}: StackedBarsProps) {
  const { totals, heights } = stackedColumns(series.map((item) => item.values))
  const shown = series.slice(0, heights[0]?.length ?? 0).map((item, index) => ({
    key: `s${index}`,
    label: item.label,
    values: item.values,
    tone: stackTones[item.tone ?? stackCycle[index % stackCycle.length] ?? "primary"],
  }))
  const blank = totals.every((total) => total <= 0)
  const value = (raw: number | undefined) => format(raw !== undefined && Number.isFinite(raw) && raw > 0 ? raw : 0)
  const columns = totals.map((total, bar) => ({
    key: `b${bar}`,
    category: labels?.[bar] || String(bar + 1),
    total,
    parts: shown.map((item, index) => ({
      key: item.key,
      tone: item.tone,
      height: heights[bar]?.[index] ?? 0,
      text: value(item.values[bar]),
    })),
  }))
  return (
    <div
      data-slot="widget-chart"
      data-kind="stacked-bar"
      className={cn(
        "grid min-h-0 min-w-0 flex-1 gap-1.5 group-data-flat/widget:mt-2 group-data-flat/widget:rounded-xl group-data-flat/widget:bg-surface group-data-flat/widget:p-2.5 group-data-flat/widget:text-foreground",
        legend && !blank ? "grid-rows-[minmax(6rem,1fr)_auto_auto]" : "grid-rows-[minmax(6rem,1fr)_auto]",
        className,
      )}
      {...props}
    >
      {blank ? (
        <p className="row-span-2 self-center text-xs text-muted-foreground">
          <span className="sr-only">{label}: </span>
          {empty}
        </p>
      ) : (
        <>
          <div aria-hidden data-slot="widget-chart-bars" className="flex h-full min-h-0 min-w-0 items-end gap-0.75">
            {columns.map((column) => (
              <span
                key={column.key}
                title={`${column.category} · ${format(column.total)}`}
                className="flex h-full min-w-0.75 flex-1 flex-col-reverse gap-px"
              >
                {column.parts.map((part) =>
                  part.height > 0 ? (
                    <i
                      key={part.key}
                      className={cn("block rounded-xs", part.tone)}
                      style={{ height: `${part.height}%` }}
                    />
                  ) : null,
                )}
              </span>
            ))}
          </div>
          {startLabel || endLabel ? (
            <div aria-hidden className="flex min-w-0 justify-between gap-2 text-2xs text-muted-foreground tabular-nums">
              <span className="min-w-0 truncate" dir="auto">
                {startLabel}
              </span>
              <span className="min-w-0 truncate" dir="auto">
                {endLabel}
              </span>
            </div>
          ) : (
            <span aria-hidden />
          )}
          {legend && (
            <ul
              aria-hidden
              data-slot="widget-chart-legend"
              className="flex min-w-0 flex-wrap gap-x-3 gap-y-1 text-2xs text-muted-foreground"
            >
              {shown.map((item) => (
                <li key={item.key} className="flex max-w-full min-w-0 items-center gap-1.5">
                  <i className={cn("block size-2 shrink-0 rounded-xs", item.tone)} />
                  <span className="min-w-0 truncate" dir="auto" title={item.label}>
                    {item.label}
                  </span>
                </li>
              ))}
            </ul>
          )}
          <table data-slot="widget-chart-table" className="sr-only">
            <caption>{label}</caption>
            <thead>
              <tr>
                <th scope="col">{categoryHeader}</th>
                {shown.map((item) => (
                  <th key={item.key} scope="col">
                    {item.label}
                  </th>
                ))}
                <th scope="col">{totalHeader}</th>
              </tr>
            </thead>
            <tbody>
              {columns.map((column) => (
                <tr key={column.key}>
                  <th scope="row">{column.category}</th>
                  {column.parts.map((part) => (
                    <td key={part.key}>{part.text}</td>
                  ))}
                  <td>{format(column.total)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}
    </div>
  )
}

const width = 240
const height = 56
const maxLabels = 24

function WidgetChart({
  kind = "line",
  values = noValues,
  series = noSeries,
  labels,
  label,
  bleed = false,
  empty = widgetChartLabels.empty,
  format = fmt,
  startLabel,
  endLabel,
  categoryHeader = widgetChartLabels.categoryHeader,
  totalHeader = widgetChartLabels.totalHeader,
  legend = true,
  className,
  ...props
}: WidgetChartProps) {
  if (kind === "stacked-bar") {
    return (
      <StackedBars
        series={series}
        labels={labels}
        label={label}
        empty={empty}
        format={format}
        startLabel={startLabel}
        endLabel={endLabel}
        categoryHeader={categoryHeader}
        totalHeader={totalHeader}
        legend={legend}
        className={className}
        {...props}
      />
    )
  }
  if (kind === "bar") {
    const rects = barRects(values, { width: 100, height: 100, minHeight: 6 })
    const withLabels = labels && labels.length === rects.length && rects.length <= maxLabels ? labels : undefined
    return (
      <div
        data-slot="widget-chart"
        data-kind={kind}
        role={rects.length === 0 ? undefined : "img"}
        aria-label={rects.length === 0 ? undefined : label}
        className={cn(
          "mt-3.5 grid min-h-0 min-w-0 flex-1 auto-cols-fr grid-flow-col items-end gap-2",
          rects.length === 0 && "flex items-center",
          className,
        )}
        {...props}
      >
        {rects.length === 0 ? (
          <p className="text-xs text-(--wa-muted)">{empty}</p>
        ) : (
          rects.map((rect, index) => (
            <span
              key={rect.x}
              aria-hidden
              className="grid h-full min-w-0 grid-rows-[minmax(0,1fr)_auto] items-end gap-1.5 text-center"
            >
              <i
                className={cn(
                  "block min-h-1.5 rounded-lg",
                  index === rects.length - 1
                    ? "bg-(--wa-ink)"
                    : "bg-[color-mix(in_oklab,var(--wa)_22%,var(--wa-track))]",
                )}
                style={{ height: `${fmt(rect.height)}%` }}
              />
              {withLabels && (
                <em className="min-w-0 truncate text-2xs text-(--wa-muted) not-italic" dir="auto">
                  {withLabels[index]}
                </em>
              )}
            </span>
          ))
        )}
      </div>
    )
  }

  const points = linePoints(values, { width, height, inset: 4 })
  const last = points.at(-1)
  return (
    <div
      data-slot="widget-chart"
      data-kind={kind}
      className={cn(
        "relative min-w-0",
        kind === "spark" ? "h-7" : "min-h-12 flex-1",
        bleed && "-mx-3.5 -mb-3.5 mt-auto h-14 flex-none",
        className,
      )}
      {...props}
    >
      {points.length === 0 ? (
        <p className="text-xs text-(--wa-muted)">{empty}</p>
      ) : (
        <>
          <svg
            role="img"
            aria-label={label}
            viewBox={`0 0 ${width} ${height}`}
            preserveAspectRatio="none"
            className="block size-full overflow-visible"
          >
            {kind === "line" && <path d={areaPath(points, height)} className="fill-(--wa-ink)/18" />}
            <path
              d={linePath(points)}
              vectorEffect="non-scaling-stroke"
              strokeWidth="2.25"
              strokeLinecap="round"
              strokeLinejoin="round"
              className="fill-none stroke-(--wa-ink)"
            />
          </svg>
          {kind === "line" && last && (
            <span
              aria-hidden
              className="absolute size-2 -translate-1/2 rounded-full bg-(--wa-ink) ring-2 ring-(--wa-bg)"
              style={{ left: `${(last.x / width) * 100}%`, top: `${(last.y / height) * 100}%` }}
            />
          )}
        </>
      )}
    </div>
  )
}

export { WidgetChart }
