import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import type { Bounds, Project } from "./mirror"

export interface TapTarget {
  id: string
  name?: string
  bounds: Bounds
}

export interface NumberedTarget extends TapTarget {
  number: number
}

export function numberTargets(targets: readonly TapTarget[], start = 1): NumberedTarget[] {
  const sorted = targets.toSorted((a, b) => a.bounds[1] - b.bounds[1] || a.bounds[0] - b.bounds[0])
  const rows: TapTarget[][] = []
  for (const target of sorted) {
    const row = rows.at(-1)
    const first = row?.[0]
    const height = Math.max(1, target.bounds[3] - target.bounds[1])
    if (row && first && target.bounds[1] - first.bounds[1] < height / 2) row.push(target)
    else rows.push([target])
  }
  return rows
    .flatMap((row) => row.toSorted((a, b) => a.bounds[0] - b.bounds[0]))
    .map((target, index) => ({ id: target.id, name: target.name, bounds: target.bounds, number: start + index }))
}

export interface NumberOverlayLabels {
  label: string
  target: (number: number, name: string) => string
}

export const numberOverlayLabels: NumberOverlayLabels = {
  label: "Numbers",
  target: (number, name) => (name ? `${number}, ${name}` : String(number)),
}

export interface NumberOverlayProps extends Omit<ComponentProps<"div">, "children"> {
  targets: readonly TapTarget[]
  project: Project
  start?: number
  onPick: (id: string, number: number) => void
  labels?: Partial<NumberOverlayLabels>
}

function NumberOverlay({ targets, project, start, onPick, labels, className, ...props }: NumberOverlayProps) {
  const l = { ...numberOverlayLabels, ...labels }
  const numbered = numberTargets(targets, start)
  return (
    <div
      data-slot="number-overlay"
      role="group"
      aria-label={l.label}
      className={cn("pointer-events-none absolute inset-0 overflow-hidden", className)}
      {...props}
    >
      {numbered.map((target) => {
        const rect = project(target.bounds)
        return (
          <button
            key={target.id}
            type="button"
            data-slot="number-overlay-target"
            data-number={target.number}
            aria-label={l.target(target.number, target.name?.trim() ?? "")}
            title={target.name}
            className="pointer-events-auto absolute flex min-h-6 min-w-6 items-center justify-center rounded-md bg-foreground px-1 text-sm font-semibold text-background tabular-nums shadow-float outline-hidden focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            style={{ left: rect.left, top: rect.top }}
            onClick={() => onPick(target.id, target.number)}
          >
            {target.number}
          </button>
        )
      })}
    </div>
  )
}

export { NumberOverlay }
