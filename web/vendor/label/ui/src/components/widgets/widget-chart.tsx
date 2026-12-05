import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { areaPath, barRects, fmt, linePath, linePoints } from "./chart-path"

export type WidgetChartKind = "line" | "spark" | "bar"

export interface WidgetChartProps extends Omit<ComponentProps<"div">, "children"> {
  kind?: WidgetChartKind
  values: readonly number[]
  labels?: readonly string[]
  label: string
  bleed?: boolean
  empty?: string
}

export interface WidgetChartLabels {
  empty: string
}

export const widgetChartLabels: WidgetChartLabels = {
  empty: "No data",
}

const width = 240
const height = 56
const maxLabels = 24

function WidgetChart({
  kind = "line",
  values,
  labels,
  label,
  bleed = false,
  empty = widgetChartLabels.empty,
  className,
  ...props
}: WidgetChartProps) {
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
