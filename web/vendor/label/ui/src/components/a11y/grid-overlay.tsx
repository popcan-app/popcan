import type { ComponentProps, KeyboardEvent, MouseEvent } from "react"
import { cn } from "../../lib/utils"

export interface GridArea {
  x: number
  y: number
  width: number
  height: number
}

export function gridArea(path: readonly number[], rows = 3, columns = 3): GridArea {
  let area: GridArea = { x: 0, y: 0, width: 1, height: 1 }
  for (const cell of path) {
    const index = Math.min(rows * columns, Math.max(1, Math.trunc(cell))) - 1
    const width = area.width / columns
    const height = area.height / rows
    area = {
      x: area.x + (index % columns) * width,
      y: area.y + Math.floor(index / columns) * height,
      width,
      height,
    }
  }
  return area
}

export function gridCenter(path: readonly number[], rows = 3, columns = 3): { x: number; y: number } {
  const area = gridArea(path, rows, columns)
  return { x: area.x + area.width / 2, y: area.y + area.height / 2 }
}

export interface GridOverlayLabels {
  label: string
  cell: (number: number) => string
  zoomHint: string
  tapHint: string
}

export const gridOverlayLabels: GridOverlayLabels = {
  label: "Grid",
  cell: (number) => `Square ${number}`,
  zoomHint: "Enter shows smaller squares, Shift+Enter taps",
  tapHint: "Enter taps",
}

export interface GridOverlayProps extends Omit<ComponentProps<"div">, "children"> {
  rows?: number
  columns?: number
  path?: readonly number[]
  maxDepth?: number
  onZoom: (path: number[]) => void
  onTap: (path: number[]) => void
  labels?: Partial<GridOverlayLabels>
}

const percent = (value: number) => `${value * 100}%`
const noPath: readonly number[] = []

function GridOverlay({
  rows = 3,
  columns = 3,
  path = noPath,
  maxDepth = 3,
  onZoom,
  onTap,
  labels,
  className,
  onKeyDown,
  ...props
}: GridOverlayProps) {
  const l = { ...gridOverlayLabels, ...labels }
  const area = gridArea(path, rows, columns)
  const last = path.length + 1 >= maxDepth
  const count = rows * columns
  const pick = (cell: number, tap: boolean) => {
    const next = [...path, cell]
    if (tap || last) onTap(next)
    else onZoom(next)
  }
  const shades = [
    { left: 0, top: 0, width: 1, height: area.y },
    { left: 0, top: area.y + area.height, width: 1, height: 1 - area.y - area.height },
    { left: 0, top: area.y, width: area.x, height: area.height },
    { left: area.x + area.width, top: area.y, width: 1 - area.x - area.width, height: area.height },
  ].filter((shade) => shade.width > 0 && shade.height > 0)
  return (
    <div
      data-slot="grid-overlay"
      role="group"
      aria-label={l.label}
      data-depth={path.length}
      className={cn("absolute inset-0 overflow-hidden", className)}
      onKeyDown={(event: KeyboardEvent<HTMLDivElement>) => {
        onKeyDown?.(event)
        if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey) return
        const digit = /^[1-9]$/.test(event.key) ? Number(event.key) : 0
        if (digit < 1 || digit > count) return
        event.preventDefault()
        pick(digit, event.shiftKey)
      }}
      {...props}
    >
      {shades.map((shade) => (
        <div
          key={`${shade.left}-${shade.top}`}
          aria-hidden
          className="absolute bg-stage/55"
          style={{
            left: percent(shade.left),
            top: percent(shade.top),
            width: percent(shade.width),
            height: percent(shade.height),
          }}
        />
      ))}
      <div
        data-slot="grid-overlay-area"
        className="absolute grid"
        style={{
          left: percent(area.x),
          top: percent(area.y),
          width: percent(area.width),
          height: percent(area.height),
          gridTemplateColumns: `repeat(${columns}, minmax(0, 1fr))`,
          gridTemplateRows: `repeat(${rows}, minmax(0, 1fr))`,
        }}
      >
        {Array.from({ length: count }, (_, index) => index + 1).map((cell) => (
          <button
            key={cell}
            type="button"
            data-slot="grid-overlay-cell"
            data-cell={cell}
            aria-label={l.cell(cell)}
            aria-description={last ? l.tapHint : l.zoomHint}
            className="group/cell relative grid min-h-6 min-w-6 place-items-center border border-dashed border-stage-foreground/70 bg-transparent outline-hidden focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-primary"
            onClick={(event: MouseEvent) => pick(cell, event.shiftKey)}
            onKeyDown={(event) => {
              if (event.key !== "Enter" || !event.shiftKey) return
              event.preventDefault()
              pick(cell, true)
            }}
          >
            <span
              aria-hidden
              className="rounded-md bg-foreground px-1.5 text-sm font-semibold text-background tabular-nums shadow-float"
            >
              {cell}
            </span>
          </button>
        ))}
      </div>
    </div>
  )
}

export { GridOverlay }
