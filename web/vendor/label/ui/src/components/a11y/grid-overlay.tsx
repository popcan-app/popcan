import { ZoomOut } from "lucide-react"
import {
  useEffect,
  useEffectEvent,
  useRef,
  useState,
  type ComponentProps,
  type KeyboardEvent,
  type MouseEvent,
} from "react"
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
  backHint: string
  back: string
}

export const gridOverlayLabels: GridOverlayLabels = {
  label: "Grid",
  cell: (number) => `Square ${number}`,
  zoomHint: "Enter shows smaller squares, Shift+Enter taps",
  tapHint: "Enter taps",
  backHint: "Backspace shows larger squares",
  back: "Larger squares",
}

export interface GridOverlayProps extends Omit<ComponentProps<"div">, "children"> {
  rows?: number
  columns?: number
  path?: readonly number[]
  maxDepth?: number
  entryDelay?: number
  onZoom: (path: number[]) => void
  onTap: (path: number[]) => void
  labels?: Partial<GridOverlayLabels>
}

const percent = (value: number) => `${value * 100}%`
const noPath: readonly number[] = []

export function gridEntry(typed: string, count: number): "wait" | "pick" | "drop" {
  const value = Number(typed)
  if (!/^[1-9]\d*$/.test(typed) || value > count) return "drop"
  return value * 10 > count ? "pick" : "wait"
}

function GridOverlay({
  rows = 3,
  columns = 3,
  path = noPath,
  maxDepth = 3,
  entryDelay = 1000,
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
  const pathKey = `${path.join(".")}/${count}`
  const [entry, setEntry] = useState({ key: pathKey, typed: "", tap: false })
  const current = entry.key === pathKey ? entry : { key: pathKey, typed: "", tap: false }
  const typed = current.typed
  const pick = (cell: number, tap: boolean) => {
    const next = [...path, cell]
    if (tap || last) onTap(next)
    else onZoom(next)
  }
  const clear = () => setEntry({ key: pathKey, typed: "", tap: false })
  const commit = (digits: string, tap: boolean) => {
    clear()
    if (digits && gridEntry(digits, count) !== "drop") pick(Number(digits), tap)
  }
  const expire = useEffectEvent(() => commit(current.typed, current.tap))
  useEffect(() => {
    if (!typed) return undefined
    const timer = setTimeout(expire, entryDelay)
    return () => clearTimeout(timer)
  }, [typed, entryDelay])
  const type = (digit: string, shift: boolean) => {
    const digits = typed + digit
    const tap = current.tap || shift
    const state = gridEntry(digits, count)
    if (state === "drop") clear()
    else if (state === "pick") commit(digits, tap)
    else setEntry({ key: pathKey, typed: digits, tap })
  }
  const refocus = useRef<{ root: HTMLElement; cell: number; from: string }>(undefined)
  useEffect(() => {
    const target = refocus.current
    if (!target || target.from === pathKey) return
    refocus.current = undefined
    target.root.querySelector<HTMLElement>(`[data-cell="${target.cell}"]`)?.focus()
  }, [pathKey])
  const back = (from: EventTarget | null) => {
    clear()
    if (path.length === 0) return
    const button = from instanceof HTMLElement ? from.closest<HTMLElement>('[data-slot="grid-overlay-back"]') : null
    const root = button?.closest<HTMLElement>('[data-slot="grid-overlay"]')
    if (root && path.length === 1) refocus.current = { root, cell: path[0] ?? 1, from: pathKey }
    onZoom(path.slice(0, -1))
  }
  const hint = path.length > 0 ? `${last ? l.tapHint : l.zoomHint}. ${l.backHint}` : last ? l.tapHint : l.zoomHint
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
        const pending = typed !== ""
        if (event.key === "Enter") {
          const cell = Number((event.target as HTMLElement).closest<HTMLElement>("[data-cell]")?.dataset.cell ?? 0)
          if (pending) {
            event.preventDefault()
            commit(typed, current.tap || event.shiftKey)
          } else if (event.shiftKey && cell > 0) {
            event.preventDefault()
            pick(cell, true)
          }
          return
        }
        if (event.key === "Escape" && pending) {
          event.preventDefault()
          clear()
          return
        }
        if (event.key === "Backspace") {
          if (!pending && path.length === 0) return
          event.preventDefault()
          if (pending) setEntry({ ...current, typed: typed.slice(0, -1), tap: typed.length > 1 && current.tap })
          else back(event.target)
          return
        }
        const digit = /^[0-9]$/.exec(event.key)?.[0] ?? /^(?:Digit|Numpad)([0-9])$/.exec(event.code)?.[1]
        if (digit === undefined) return
        event.preventDefault()
        type(digit, event.shiftKey)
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
            data-typed={typed && String(cell).startsWith(typed) ? "" : undefined}
            aria-label={l.cell(cell)}
            aria-description={hint}
            className="group/cell relative grid min-h-6 min-w-6 place-items-center border border-dashed border-stage-foreground/70 bg-transparent outline-hidden focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-primary data-typed:bg-primary/25"
            onClick={(event: MouseEvent) => pick(cell, event.shiftKey)}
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
      {typed && (
        <span
          data-slot="grid-overlay-typed"
          aria-hidden
          className="absolute start-2 top-2 rounded-md bg-primary px-2 text-base font-semibold text-primary-foreground tabular-nums shadow-float"
        >
          {typed}
        </span>
      )}
      {path.length > 0 && (
        <button
          type="button"
          data-slot="grid-overlay-back"
          aria-keyshortcuts="Backspace"
          className="absolute end-2 top-2 inline-flex min-h-8 items-center gap-1.5 rounded-md bg-foreground px-2.5 text-sm font-medium text-background shadow-float outline-hidden focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
          onClick={(event) => back(event.currentTarget)}
        >
          <ZoomOut aria-hidden className="size-4" />
          {l.back}
        </button>
      )}
    </div>
  )
}

export { GridOverlay }
